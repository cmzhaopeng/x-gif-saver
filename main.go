// x-gif-saver：把 X（Twitter）公开帖子里的动图/视频下载下来，并转成 gif、mp4 或 webp。
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const version = "0.1.0"

type options struct {
	format  string
	fps     int
	width   int
	outDir  string
	ffmpeg  string
	proxy   string
	quality int
	keepMP4 bool
}

func main() {
	var o options
	var listFile string
	var showVer bool
	flag.StringVar(&o.format, "f", "gif", "输出格式：gif、mp4 或 webp")
	flag.IntVar(&o.fps, "fps", 0, "帧率，0 表示自动（gif/webp 默认 15，mp4 保持原样）")
	flag.IntVar(&o.width, "w", 0, "输出宽度（像素，按比例缩放），0 表示自动（gif/webp 默认最大 480，mp4 保持原样）")
	flag.StringVar(&o.outDir, "o", ".", "输出目录")
	flag.StringVar(&o.ffmpeg, "ffmpeg", "", "ffmpeg 程序路径（默认在 PATH 和程序同目录里找）")
	flag.StringVar(&o.proxy, "proxy", "", "代理地址，例如 http://127.0.0.1:7890 或 socks5://127.0.0.1:1080（不填则用系统环境变量 HTTPS_PROXY）")
	flag.IntVar(&o.quality, "q", 75, "webp 质量 0-100")
	flag.BoolVar(&o.keepMP4, "keep", false, "转换后保留下载的原始 MP4")
	flag.StringVar(&listFile, "i", "", "从文本文件读取链接（每行一个）")
	flag.BoolVar(&showVer, "version", false, "显示版本")
	flag.Usage = usage
	flag.Parse()

	if showVer {
		fmt.Println("x-gif-saver", version)
		return
	}
	o.format = strings.ToLower(strings.TrimPrefix(o.format, "."))
	if o.format != "gif" && o.format != "mp4" && o.format != "webp" {
		fatal("不支持的格式：%s（只能是 gif、mp4、webp）", o.format)
	}

	inputs := flag.Args()
	if listFile != "" {
		lines, err := readLines(listFile)
		if err != nil {
			fatal("读取 %s 失败：%v", listFile, err)
		}
		inputs = append(inputs, lines...)
	}
	interactive := false
	if len(inputs) == 0 {
		// 双击运行时没有参数：进入交互模式，粘贴一行链接回车一次
		interactive = true
		fmt.Println("x-gif-saver", version, "— 粘贴 X 帖子链接后回车（可一次贴多个，用空格隔开），直接回车退出。")
		fmt.Printf("输出格式 %s，保存到 %s\n", o.format, absPath(o.outDir))
	}

	ff := findFFmpeg(o.ffmpeg)
	if ff == "" && o.format != "mp4" {
		fmt.Fprintln(os.Stderr, "提示：没找到 ffmpeg，没法转成", o.format, "，这次先直接保存 MP4。安装方法见 README。")
	}

	if err := os.MkdirAll(o.outDir, 0o755); err != nil {
		fatal("创建输出目录失败：%v", err)
	}
	client, err := newClient(o.proxy)
	if err != nil {
		fatal("%v", err)
	}

	failed := 0
	run := func(items []string) {
		for _, in := range items {
			if strings.TrimSpace(in) == "" {
				continue
			}
			if err := process(client, ff, o, in); err != nil {
				failed++
				fmt.Fprintf(os.Stderr, "✗ %s：%v\n", in, err)
			}
		}
	}

	if interactive {
		sc := bufio.NewScanner(os.Stdin)
		for {
			fmt.Print("> ")
			if !sc.Scan() {
				break
			}
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				break
			}
			run(strings.Fields(line))
		}
		return
	}
	run(inputs)
	if failed > 0 {
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `x-gif-saver %s — 保存 X（Twitter）帖子里的动图和视频

用法：
  x-gif-saver [选项] 帖子链接 [帖子链接 ...]
  x-gif-saver [选项] 本地文件.mp4          （只做格式转换）
  x-gif-saver                              （不带参数：交互模式，逐行粘贴链接）

例子：
  x-gif-saver https://x.com/someone/status/1234567890123456789
  x-gif-saver -f webp -w 360 -fps 12 链接1 链接2
  x-gif-saver -f mp4 -o D:\gifs 链接
  x-gif-saver -proxy http://127.0.0.1:7890 链接

选项：
`, version)
	flag.PrintDefaults()
}

func fatal(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "错误："+format+"\n", a...)
	os.Exit(2)
}

func readLines(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out, sc.Err()
}

func absPath(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

func newClient(proxy string) (*http.Client, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if proxy != "" {
		pu, err := url.Parse(proxy)
		if err != nil || pu.Host == "" {
			return nil, fmt.Errorf("代理地址不对：%s", proxy)
		}
		tr.Proxy = http.ProxyURL(pu)
	}
	return &http.Client{Transport: tr, Timeout: 5 * time.Minute}, nil
}

// findFFmpeg 依次找：-ffmpeg 参数、程序所在目录、PATH。
func findFFmpeg(flagPath string) string {
	if flagPath != "" {
		if _, err := os.Stat(flagPath); err == nil {
			return flagPath
		}
		fmt.Fprintln(os.Stderr, "提示：-ffmpeg 指定的路径不存在：", flagPath)
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		for _, n := range []string{"ffmpeg.exe", "ffmpeg"} {
			p := filepath.Join(dir, n)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
	}
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p
	}
	return ""
}

var unsafeChars = regexp.MustCompile(`[^A-Za-z0-9_\-]`)

func process(c *http.Client, ff string, o options, in string) error {
	// 本地 MP4：只做转换
	if st, err := os.Stat(in); err == nil && !st.IsDir() {
		base := strings.TrimSuffix(filepath.Base(in), filepath.Ext(in))
		out := uniquePath(filepath.Join(o.outDir, base+"."+o.format))
		if ff == "" {
			return errors.New("转换本地文件需要 ffmpeg")
		}
		if err := convert(ff, in, out, o, true); err != nil {
			return err
		}
		fmt.Println("✓", out)
		return nil
	}

	id, err := parseTweetID(in)
	if err != nil {
		return err
	}
	tw, err := fetchTweet(c, id)
	if err != nil {
		return err
	}
	user := unsafeChars.ReplaceAllString(tw.User, "")
	if user == "" {
		user = "x"
	}
	for i, m := range tw.Medias {
		name := fmt.Sprintf("%s_%s", user, tw.ID)
		if len(tw.Medias) > 1 {
			name += fmt.Sprintf("_%d", i+1)
		}
		tmp := filepath.Join(o.outDir, name+".download.mp4")
		if err := download(c, m.URL, tmp); err != nil {
			os.Remove(tmp)
			return fmt.Errorf("下载第 %d 个失败：%w", i+1, err)
		}
		format := o.format
		if ff == "" {
			format = "mp4"
		}
		out := uniquePath(filepath.Join(o.outDir, name+"."+format))

		if format == "mp4" && (ff == "" || (o.fps == 0 && o.width == 0)) {
			// 不需要重新编码，直接改名
			if err := os.Rename(tmp, out); err != nil {
				return err
			}
		} else {
			if err := convert(ff, tmp, out, o, m.Kind == "video"); err != nil {
				os.Remove(tmp)
				return err
			}
			if o.keepMP4 {
				os.Rename(tmp, uniquePath(filepath.Join(o.outDir, name+".orig.mp4")))
			} else {
				os.Remove(tmp)
			}
		}
		kind := "动图"
		if m.Kind == "video" {
			kind = "视频"
		}
		fmt.Printf("✓ [%s] %s\n", kind, out)
	}
	return nil
}

func uniquePath(p string) string {
	if _, err := os.Stat(p); os.IsNotExist(err) {
		return p
	}
	ext := filepath.Ext(p)
	base := strings.TrimSuffix(p, ext)
	for i := 2; ; i++ {
		q := fmt.Sprintf("%s(%d)%s", base, i, ext)
		if _, err := os.Stat(q); os.IsNotExist(err) {
			return q
		}
	}
}

func download(c *http.Client, u, dst string) error {
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// convert 调用 ffmpeg 转格式。hasAudio 为真时 mp4 输出保留声音。
func convert(ff, in, out string, o options, hasAudio bool) error {
	fps, width := o.fps, o.width
	var filters []string
	var args []string
	switch o.format {
	case "gif", "webp":
		if fps == 0 {
			fps = 15
		}
		filters = append(filters, fmt.Sprintf("fps=%d", fps))
		if width > 0 {
			filters = append(filters, fmt.Sprintf("scale=%d:-1:flags=lanczos", width))
		} else {
			// 宽度超过 480 时缩到 480，小的保持原样
			filters = append(filters, "scale='min(480,iw)':-2:flags=lanczos")
		}
	case "mp4":
		if fps > 0 {
			filters = append(filters, fmt.Sprintf("fps=%d", fps))
		}
		if width > 0 {
			filters = append(filters, fmt.Sprintf("scale=%d:-2:flags=lanczos", width))
		}
	}
	vf := strings.Join(filters, ",")

	args = []string{"-hide_banner", "-loglevel", "error", "-y", "-i", in}
	switch o.format {
	case "gif":
		// 先生成调色板再上色，画质比直接转好很多
		args = append(args,
			"-filter_complex", vf+",split[a][b];[a]palettegen=stats_mode=diff[p];[b][p]paletteuse=dither=bayer:bayer_scale=5:diff_mode=rectangle",
			"-loop", "0", out)
	case "webp":
		args = append(args, "-vf", vf, "-c:v", "libwebp", "-lossless", "0",
			"-q:v", fmt.Sprint(o.quality), "-compression_level", "6",
			"-loop", "0", "-an", out)
	case "mp4":
		if vf != "" {
			args = append(args, "-vf", vf)
		}
		args = append(args, "-c:v", "libx264", "-pix_fmt", "yuv420p", "-crf", "20", "-preset", "medium", "-movflags", "+faststart")
		if hasAudio {
			args = append(args, "-c:a", "aac", "-b:a", "128k")
		} else {
			args = append(args, "-an")
		}
		args = append(args, out)
	}
	cmd := exec.Command(ff, args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		os.Remove(out)
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 500 {
			msg = msg[len(msg)-500:]
		}
		return fmt.Errorf("ffmpeg 转换失败：%v %s", err, msg)
	}
	return nil
}
