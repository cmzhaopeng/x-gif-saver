# x-gif-saver

把 X（Twitter）公开帖子里的动图和视频存下来，并转成 **GIF / MP4 / WebP**。Go 写的单文件程序，不用装 Python。

> X 上标着 “GIF” 的动图，其实是无声 MP4。本工具下载最高码率的 MP4，再用 ffmpeg 转格式；转 GIF 时先生成调色板再上色，画质比直接转好很多。

## 下载

到 [Releases 页面](https://github.com/cmzhaopeng/x-gif-saver/releases/latest) 下载编好的程序：

| 系统 | 文件 |
|---|---|
| Windows 64 位 | `x-gif-saver-windows-amd64.exe` |
| Linux x86_64 | `x-gif-saver-linux-amd64` |
| Linux ARM64 | `x-gif-saver-linux-arm64` |

## 安装 ffmpeg（转 GIF / WebP 需要）

没有 ffmpeg 也能用，只是会直接保存 MP4。

**Windows**（任选一种）：

1. 命令行装：`winget install Gyan.FFmpeg`，装完重开命令行窗口。
2. 手动：到 gyan.dev 下载 ffmpeg 的 release essentials 压缩包，解压后把 `bin\ffmpeg.exe` 复制到和 `x-gif-saver-windows-amd64.exe` 同一个文件夹里，程序会自己找到。

**Linux**：

```
sudo apt install ffmpeg        # Debian / Ubuntu
sudo dnf install ffmpeg        # Fedora（需启用 RPM Fusion）
```

Linux 下载后先加执行权限：

```
chmod +x x-gif-saver-linux-amd64
```

## 用法

### 最简单：双击运行（Windows）

双击 exe，会出现一个窗口，把帖子链接粘贴进去回车即可，文件保存在 exe 所在的文件夹。可以连续粘贴多条，直接回车退出。

### 命令行

```
x-gif-saver https://x.com/某人/status/1234567890123456789
```

常用例子：

```
# 存成 WebP，宽 360，每秒 12 帧
x-gif-saver -f webp -w 360 -fps 12 链接1 链接2

# 只要原始 MP4，存到 D:\gifs
x-gif-saver -f mp4 -o D:\gifs 链接

# 一次处理一个文件里的所有链接（每行一个，# 开头的行忽略）
x-gif-saver -i links.txt

# 已经有的本地 MP4，只做格式转换
x-gif-saver -f gif 某个视频.mp4

# 需要代理时
x-gif-saver -proxy http://127.0.0.1:7890 链接
```

### 选项

| 选项 | 默认 | 说明 |
|---|---|---|
| `-f` | `gif` | 输出格式：`gif`、`mp4`、`webp` |
| `-w` | 自动 | 输出宽度（像素，按比例缩放）。GIF/WebP 默认最宽 480，MP4 默认不变 |
| `-fps` | 自动 | 帧率。GIF/WebP 默认 15，MP4 默认不变 |
| `-o` | 当前目录 | 输出目录 |
| `-q` | `75` | WebP 质量 0–100 |
| `-keep` | 关 | 转换后保留下载的原始 MP4（存为 `.orig.mp4`） |
| `-i` | | 从文本文件读链接 |
| `-proxy` | | 代理，支持 `http://` 和 `socks5://`。不填时会用环境变量 `HTTPS_PROXY` |
| `-ffmpeg` | 自动找 | ffmpeg 路径。默认先找程序同目录，再找 PATH |

文件名是 `用户名_帖子ID.格式`，一条帖子里有多个动图/视频时加 `_1`、`_2`。同名文件已存在时自动加 `(2)`，不会覆盖。

## 支持的链接

`x.com`、`twitter.com`、`mobile.twitter.com` 的帖子链接，带不带 `?s=20` 之类的尾巴都行，`/video/1` 结尾的也行，也可以直接给帖子 ID。帖子本身没有动图、但引用了一条有动图的帖子时，会存引用帖子里的。

## 限制

- 只能取公开帖子。受保护账号、需要登录、敏感内容需确认的帖子取不到。
- 取帖子信息先用 X 网页嵌入用的公开接口（cdn.syndication.twimg.com），失败再用 fxtwitter 的公开接口（api.fxtwitter.com）。如果 X 改了接口，可能需要更新程序。
- 在国内访问 X 需要代理：用 `-proxy`，或设置 `HTTPS_PROXY` 环境变量。

## 自己编译

需要 Go 1.21 以上，没有第三方依赖：

```
go test ./...
go build -o x-gif-saver .

# 交叉编译 Windows 版
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o x-gif-saver.exe .
```

Windows 的 PowerShell 里交叉编译 Linux 版：

```
$env:GOOS="linux"; $env:GOARCH="amd64"; go build -trimpath -ldflags "-s -w" -o x-gif-saver .
```

## 文件

- `main.go`：命令行、下载、调用 ffmpeg 转换
- `fetch.go`：解析帖子链接，从公开接口取最高码率的 MP4 地址
- `main_test.go`：测试（用本地模拟接口和 ffmpeg 生成的测试视频跑完整流程）
