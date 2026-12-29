# cap-fetch-bili

## 一句话
Read-only Bilibili CLI to fetch hot/rank/search/UP videos and extract ASR-ready audio.

## 何时用
抓取或搜索B站热门、排行、UP主视频并提取音频。

## 怎么调
```bash
bili hot -n 5 --yaml                    # 热门
bili rank --yaml                        # 全站排行
bili search 关键词 --type video -n 5 --yaml
bili user-videos <UID> -n 10 --yaml     # 某 UP 的视频列表
bili audio BV1ABcsztEcY -s 60 -o /tmp   # 下音频并切段（ASR 用）
bili --json …                           # 机器可读的另一种输出（与 --yaml 二选一）
```
写操作（都需要先 `bili login` 扫码）：`coin / like / triple / dynamic-post / dynamic-delete / unfollow`。

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
