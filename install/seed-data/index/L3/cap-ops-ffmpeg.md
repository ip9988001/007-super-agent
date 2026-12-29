# cap-ops-ffmpeg

## 一句话
FFmpeg for audio/video transcoding, frame and audio extraction, and stream copy cutting.

## 何时用
音视频转码、抽帧、抽音和切片

## 怎么调
```
ffmpeg -loglevel error -i in.mp4 -vn -acodec libmp3lame out.mp3   # 抽音
ffmpeg -loglevel error -i in.mp4 -vf fps=1 out_%03d.png           # 1fps 抽帧
ffprobe -v error -show_entries format=duration,size -of csv=p=0 f # 探元数据
ffmpeg -i in.mp4 -c copy -ss 00:01:00 -t 30 cut.mp4               # 无重编码切片
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
