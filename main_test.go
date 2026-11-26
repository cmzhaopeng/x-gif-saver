package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 期望值由 Node.js 按 X 嵌入组件的原始 JS 公式算出。
var tokenCases = [][2]string{
	{"20", "6dq1a2xwd93"},
	{"1234567890123456789", "2zqic77uqyk"},
	{"1859999999999999999", "4ibd1l4stfg"},
	{"1585341984679469056", "3uchycv2wqc"},
	{"1700000000000000000", "44cpgxmyurn"},
	{"1861234567890123456", "4if8o4v9nro"},
	{"463440424141459456", "14fxvks611f"},
	{"1111111111111111111", "2oynpf5u2p5"},
	{"1999999999999999999", "4uj6o5owj98"},
	{"1000000000000000", "353i5ab8p5f"},
	{"999999999999999999", "2f9lc2ug9mm"},
	{"1135291062973008832", "2r2me6z686d"},
	{"1584565378565515264", "3ua24ehg9br"},
	{"1652538454843566976", "47lp25cqdo"},
	{"1063176542484342456", "2ks2fmnswzb"},
	{"1231042471176097152", "2zffmfxznn"},
	{"1410326603648322816", "3f2o6ipc4vb"},
	{"1392821135401397632", "3djocxmoyvs"},
	{"1196965887932451360", "2wgdnhts7r6"},
	{"1374328472272571904", "3bxkvzb4xk6"},
	{"1624023318058793216", "3xqpkavrps"},
	{"1516306598143066624", "3obm8hz9kj7"},
	{"1503652299378376064", "3n7v2gxmrvc"},
	{"1544055470932355968", "3qqsk5c1ol1"},
	{"1165853131569941152", "2tqmvs3vau"},
	{"1203239940722593344", "2x38brfy8e"},
	{"1707356975904455168", "44ztiw3rine"},
	{"1452063631445502016", "3ipsizysu9"},
	{"1720632048701633920", "465iweko2lt"},
	{"1214053415740088768", "2xy27fmy48m"},
	{"1482974806673281792", "3lewhz2ydfq"},
	{"1590408499821350144", "3useyozx3fr"},
	{"1217744418208147328", "2y9nnd6b21t"},
	{"1260982672183976384", "321hs3d27be"},
	{"1646823045689219840", "3zpnaqxeqmq"},
	{"1809045445681209344", "4dva7wts3f"},
	{"1211692212392982144", "2xqn5s9rlzq"},
	{"1758157390133882368", "49fewzh9n4g"},
	{"1471098409319086528", "3kdlb69svox"},
	{"1356794975496369984", "3aehw9z7p8k"},
	{"1319093364835643008", "3741yk6v5"},
}

func TestSyndicationToken(t *testing.T) {
	for _, c := range tokenCases {
		if got := syndicationToken(c[0]); got != c[1] {
			t.Errorf("id %s: got %s want %s", c[0], got, c[1])
		}
	}
}

func TestParseTweetID(t *testing.T) {
	ok := map[string]string{
		"https://x.com/someone/status/1859999999999999999":              "1859999999999999999",
		"https://twitter.com/a_b/status/1859999999999999999?s=20&t=abc": "1859999999999999999",
		"https://mobile.twitter.com/a/statuses/1859999999999999999":     "1859999999999999999",
		"https://x.com/someone/status/1859999999999999999/video/1":      "1859999999999999999",
		"https://fxtwitter.com/someone/status/1859999999999999999":      "1859999999999999999",
		"1859999999999999999":                                "1859999999999999999",
		" https://x.com/i/web/status/1859999999999999999#m ": "1859999999999999999",
	}
	for in, want := range ok {
		got, err := parseTweetID(in)
		if err != nil || got != want {
			t.Errorf("%q: got %q err %v", in, got, err)
		}
	}
	if _, err := parseTweetID("https://x.com/someone"); err == nil {
		t.Error("应该报错")
	}
}

const synSample = `{"__typename":"Tweet","id_str":"12345","user":{"screen_name":"tester"},
"mediaDetails":[
 {"type":"photo"},
 {"type":"animated_gif","video_info":{"variants":[{"bitrate":0,"content_type":"video/mp4","url":"%s/gif.mp4"}]}},
 {"type":"video","video_info":{"variants":[
   {"content_type":"application/x-mpegURL","url":"%s/v.m3u8"},
   {"bitrate":256000,"content_type":"video/mp4","url":"%s/low.mp4"},
   {"bitrate":2176000,"content_type":"video/mp4","url":"%s/video.mp4"},
   {"bitrate":832000,"content_type":"video/mp4","url":"%s/mid.mp4"}]}}]}`

func makeMP4(t *testing.T, dir, name string, audio bool) string {
	p := filepath.Join(dir, name)
	args := []string{"-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "testsrc=size=640x360:rate=30:duration=1"}
	if audio {
		args = append(args, "-f", "lavfi", "-i", "sine=duration=1", "-c:a", "aac")
	}
	args = append(args, "-c:v", "libx264", "-pix_fmt", "yuv420p", p)
	if out, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		t.Fatalf("生成测试视频失败：%v %s", err, out)
	}
	return p
}

func TestEndToEnd(t *testing.T) {
	ff := findFFmpeg("")
	if ff == "" {
		t.Skip("没有 ffmpeg")
	}
	src := t.TempDir()
	gifMP4 := makeMP4(t, src, "gif.mp4", false)
	videoMP4 := makeMP4(t, src, "video.mp4", true)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/tweet-result":
			if r.URL.Query().Get("id") == "40404" {
				http.NotFound(w, r)
				return
			}
			u := srv.URL
			fmt.Fprintf(w, synSample, u, u, u, u, u)
		case r.URL.Path == "/gif.mp4":
			http.ServeFile(w, r, gifMP4)
		case r.URL.Path == "/video.mp4":
			http.ServeFile(w, r, videoMP4)
		case strings.HasPrefix(r.URL.Path, "/status/"):
			w.WriteHeader(404)
			fmt.Fprint(w, `{"code":404,"message":"NOT_FOUND","tweet":null}`)
		default:
			t.Errorf("不该请求：%s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	synBase, fxBase = srv.URL, srv.URL
	defer func() { synBase, fxBase = "https://cdn.syndication.twimg.com", "https://api.fxtwitter.com" }()

	c, _ := newClient("")
	for _, f := range []string{"gif", "webp", "mp4"} {
		out := t.TempDir()
		o := options{format: f, outDir: out, quality: 75}
		if err := process(c, ff, o, "https://x.com/tester/status/12345"); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		for _, n := range []string{"tester_12345_1." + f, "tester_12345_2." + f} {
			st, err := os.Stat(filepath.Join(out, n))
			if err != nil || st.Size() == 0 {
				t.Errorf("%s 没生成：%v", n, err)
			}
		}
		left, _ := filepath.Glob(filepath.Join(out, "*.download.mp4"))
		if len(left) > 0 {
			t.Errorf("临时文件没删：%v", left)
		}
	}

	// 没有 ffmpeg 时直接保存 MP4
	out := t.TempDir()
	if err := process(c, "", options{format: "gif", outDir: out}, "12345"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "tester_12345_1.mp4")); err != nil {
		t.Error("无 ffmpeg 时应保存 mp4")
	}

	// 两个接口都失败
	if err := process(c, ff, options{format: "gif", outDir: t.TempDir()}, "40404"); err == nil {
		t.Error("应该报错")
	}
}
