package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Media 是帖子里的一个动图或视频。
type Media struct {
	Kind string // "gif"（X 的动图，其实是无声 MP4）或 "video"
	URL  string // 最高码率的 MP4 地址
}

// Tweet 是从帖子里取到的信息。
type Tweet struct {
	ID     string
	User   string
	Medias []Media
}

// 接口地址（测试时可替换）
var (
	synBase = "https://cdn.syndication.twimg.com"
	fxBase  = "https://api.fxtwitter.com"
)

var idRe = regexp.MustCompile(`(?:status(?:es)?/|^)(\d{5,25})`)

// parseTweetID 从链接或纯数字里取出帖子 ID。
// 支持 x.com、twitter.com、mobile.twitter.com、fxtwitter 等链接。
func parseTweetID(s string) (string, error) {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		s = s[:i]
	}
	m := idRe.FindStringSubmatch(s)
	if m == nil {
		return "", fmt.Errorf("认不出帖子链接：%s", s)
	}
	return m[1], nil
}

// syndicationToken 复刻 X 网页嵌入组件用的 token 算法：
// ((id / 1e15) * Math.PI).toString(36).replace(/(0+|\.)/g, ”)
func syndicationToken(id string) string {
	n, err := strconv.ParseFloat(id, 64)
	if err != nil {
		return "a"
	}
	s := jsToString36(n / 1e15 * math.Pi)
	s = strings.ReplaceAll(s, "0", "")
	s = strings.ReplaceAll(s, ".", "")
	if s == "" {
		return "a"
	}
	return s
}

// jsToString36 按 V8 的 DoubleToRadixCString 算法把正数转成 36 进制字符串。
func jsToString36(value float64) string {
	const chars = "0123456789abcdefghijklmnopqrstuvwxyz"
	const radix = 36.0
	integer := math.Floor(value)
	fraction := value - integer
	delta := 0.5 * (math.Nextafter(value, math.Inf(1)) - value)
	if d := math.Nextafter(0, 1); delta < d {
		delta = d
	}
	var frac []byte
	if fraction >= delta {
		for {
			fraction *= radix
			delta *= radix
			digit := int(fraction)
			frac = append(frac, chars[digit])
			fraction -= float64(digit)
			if fraction > 0.5 || (fraction == 0.5 && digit&1 == 1) {
				if fraction+delta > 1 {
					// 进位
					for {
						if len(frac) == 0 {
							integer++
							break
						}
						c := frac[len(frac)-1]
						frac = frac[:len(frac)-1]
						d := strings.IndexByte(chars, c)
						if d+1 < int(radix) {
							frac = append(frac, chars[d+1])
							break
						}
					}
					break
				}
			}
			if fraction < delta {
				break
			}
		}
	}
	intStr := strconv.FormatInt(int64(integer), 36)
	if len(frac) == 0 {
		return intStr
	}
	return intStr + "." + string(frac)
}

// ---------- 来源一：X 官方嵌入用的 syndication 接口 ----------

type synVariant struct {
	Bitrate     int    `json:"bitrate"`
	ContentType string `json:"content_type"`
	URL         string `json:"url"`
}

type synMedia struct {
	Type      string `json:"type"`
	VideoInfo struct {
		Variants []synVariant `json:"variants"`
	} `json:"video_info"`
}

type synTweet struct {
	Typename string `json:"__typename"`
	IDStr    string `json:"id_str"`
	User     struct {
		ScreenName string `json:"screen_name"`
	} `json:"user"`
	MediaDetails []synMedia `json:"mediaDetails"`
	QuotedTweet  *synTweet  `json:"quoted_tweet"`
}

func bestMP4(vs []synVariant) string {
	var mp4 []synVariant
	for _, v := range vs {
		if v.ContentType == "video/mp4" || strings.Contains(v.URL, ".mp4") {
			mp4 = append(mp4, v)
		}
	}
	if len(mp4) == 0 {
		return ""
	}
	sort.SliceStable(mp4, func(i, j int) bool { return mp4[i].Bitrate > mp4[j].Bitrate })
	return mp4[0].URL
}

func (t *synTweet) medias() []Media {
	var out []Media
	for _, m := range t.MediaDetails {
		kind := ""
		switch m.Type {
		case "animated_gif":
			kind = "gif"
		case "video":
			kind = "video"
		default:
			continue
		}
		if u := bestMP4(m.VideoInfo.Variants); u != "" {
			out = append(out, Media{Kind: kind, URL: u})
		}
	}
	return out
}

func parseSyndication(body []byte, id string) (*Tweet, error) {
	var t synTweet
	if err := json.Unmarshal(body, &t); err != nil {
		return nil, fmt.Errorf("syndication 返回内容无法解析：%w", err)
	}
	if t.Typename == "TweetTombstone" {
		return nil, errors.New("帖子不可见（已删除、受保护或需要登录）")
	}
	tw := &Tweet{ID: id, User: t.User.ScreenName, Medias: t.medias()}
	// 帖子本身没有动图时，看看引用的帖子
	if len(tw.Medias) == 0 && t.QuotedTweet != nil {
		tw.Medias = t.QuotedTweet.medias()
		if t.QuotedTweet.User.ScreenName != "" {
			tw.User = t.QuotedTweet.User.ScreenName
		}
		if t.QuotedTweet.IDStr != "" {
			tw.ID = t.QuotedTweet.IDStr
		}
	}
	return tw, nil
}

func fetchSyndication(c *http.Client, id string) (*Tweet, error) {
	var lastErr error
	for _, tok := range []string{syndicationToken(id), "a"} {
		u := synBase + "/tweet-result?id=" + id + "&lang=en&token=" + tok
		body, err := httpGet(c, u)
		if err != nil {
			lastErr = err
			continue
		}
		return parseSyndication(body, id)
	}
	return nil, lastErr
}

// ---------- 来源二：fxtwitter 公开接口（备用） ----------

type fxResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Tweet   *struct {
		ID     string `json:"id"`
		Author struct {
			ScreenName string `json:"screen_name"`
		} `json:"author"`
		Media *struct {
			Videos []struct {
				Type     string `json:"type"`
				URL      string `json:"url"`
				Variants []struct {
					Bitrate     int    `json:"bitrate"`
					ContentType string `json:"content_type"`
					URL         string `json:"url"`
				} `json:"variants"`
			} `json:"videos"`
		} `json:"media"`
	} `json:"tweet"`
}

func parseFx(body []byte, id string) (*Tweet, error) {
	var r fxResp
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("fxtwitter 返回内容无法解析：%w", err)
	}
	if r.Tweet == nil {
		return nil, fmt.Errorf("fxtwitter：%s", r.Message)
	}
	tw := &Tweet{ID: id, User: r.Tweet.Author.ScreenName}
	if r.Tweet.Media != nil {
		for _, v := range r.Tweet.Media.Videos {
			kind := "video"
			if v.Type == "gif" {
				kind = "gif"
			}
			u := v.URL
			var vs []synVariant
			for _, x := range v.Variants {
				vs = append(vs, synVariant{Bitrate: x.Bitrate, ContentType: x.ContentType, URL: x.URL})
			}
			if b := bestMP4(vs); b != "" {
				u = b
			}
			if u != "" {
				tw.Medias = append(tw.Medias, Media{Kind: kind, URL: u})
			}
		}
	}
	return tw, nil
}

func fetchFx(c *http.Client, id string) (*Tweet, error) {
	body, err := httpGet(c, fxBase+"/status/"+id)
	if err != nil {
		return nil, err
	}
	return parseFx(body, id)
}

// fetchTweet 先用官方 syndication 接口，失败或没取到动图再用 fxtwitter。
func fetchTweet(c *http.Client, id string) (*Tweet, error) {
	t, err1 := fetchSyndication(c, id)
	if err1 == nil && len(t.Medias) > 0 {
		return t, nil
	}
	t2, err2 := fetchFx(c, id)
	if err2 == nil && len(t2.Medias) > 0 {
		return t2, nil
	}
	if err1 == nil && err2 == nil {
		return t, errors.New("这条帖子里没有动图或视频")
	}
	return nil, fmt.Errorf("取帖子信息失败：官方接口 %v；备用接口 %v", errOrOK(err1), errOrOK(err2))
}

func errOrOK(err error) string {
	if err == nil {
		return "没有动图"
	}
	return err.Error()
}

const userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0 Safari/537.36"

func httpGet(c *http.Client, u string) ([]byte, error) {
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		io.Copy(io.Discard, resp.Body)
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 20<<20))
}
