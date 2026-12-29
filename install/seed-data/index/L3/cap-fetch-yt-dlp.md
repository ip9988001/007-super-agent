# cap-fetch-yt-dlp

## 一句话
Fetch video metadata, subtitles, or downloads from platforms like YouTube.

## 何时用
抓取 YouTube 等平台视频元数据、字幕或下载视频

## 怎么调
```bash
# 元数据（最常用，不下载）
yt-dlp --skip-download --print "%(title)s | %(duration)s | %(uploader)s | %(upload_date)s" "<url>"

# 一次性拿完整 JSON 元数据
yt-dlp --skip-download --dump-json "<url>" | python3 -m json.tool | head -40

# 列字幕 / 下字幕（不碰视频流）
yt-dlp --list-subs --skip-download "<url>"
yt-dlp --skip-download --write-auto-subs --sub-langs "zh-Hans,en" --sub-format vtt -o "/tmp/%(id)s" "<url>"

# 下载（受限流可加 --extractor-args 绕过，格式可能缺）
yt-dlp -f "bv*+ba/b" -o "/tmp/%(title)s.%(ext)s" "<url>"
```
更高层封装（已实测通）：`agent-reach youtube read|subtitle|search <target> --lang zh-Hans,en`

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
