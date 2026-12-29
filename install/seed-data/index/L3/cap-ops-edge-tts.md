# cap-ops-edge-tts

## 一句话
Edge online TTS converts text to MP3 with 322 voices; playback is silent without an audio device.

## 何时用
把文字合成为 MP3 语音文件，支持多音色和长文本

## 怎么调
```bash
edge-tts --list-voices | grep zh-CN            # 挑音色
edge-tts --text "要念的字" --voice zh-CN-XiaoxiaoNeural --write-media /tmp/a.mp3  # 只要文件
edge-tts -f long.txt --voice zh-CN-YunxiNeural --write-media /tmp/b.mp3           # 长文本
edge-playback --text "hello"                   # 要现场播，依赖 mpv（本机无声）
mpv --no-video --ao=null /tmp/a.mp3            # 验证音频本身能否解码
```
**两种用法别混**：要**文件**走 `edge-tts --write-media`（稳、可复用）；要**立刻播**才用 `edge-playback`（内部先 edge-tts 到临时文件再拉 mpv，mp3 落在 `NamedTemporaryFile(delete=False)` 的临时路径，**拿不到手**）。

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
