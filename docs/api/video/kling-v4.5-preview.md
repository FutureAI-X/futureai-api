# Kling V4.5 Preview（APIMart）

## 1 概览

APIMart 提供的 Kling V4.5 Preview 视频生成模型，支持文生视频与图生视频（首帧 / 首帧 + 尾帧）。通用请求与响应格式见 [视频生成](README.md)。

| 项目 | 值 |
|---|---|
| 平台模型名 | 以管理端配置为准（示例 `Kling-V4.5-Preview`） |
| 生成方式 | 文生视频；图生视频：第 1 张图片为首帧，第 2 张为尾帧 |
| 输出 | 480P、1080P，始终带音轨 |
| 时长 | 3–45 秒 |
| 结果 | 平台对象存储的签名地址（转存自 APIMart），带 `file_id` |

`image_ids` 中的图片按**顺序**作为首帧和尾帧，不是参考图。最多 2 张：

- 不传图片：文生视频，输出比例由 `ratio` 决定；
- 传 1 张：首帧图生视频，输出比例跟随首帧；
- 传 2 张：第 1 张为首帧，第 2 张为尾帧。

本模型不支持 `video_ids` 与 `audio_ids`，传入会被忽略。

## 2 请求字段

通用字段的含义见 [视频生成](README.md#2-请求字段)。本模型的约定如下。

| 字段 | 必填 | 说明 |
|---|---|---|
| `model` | 是 | 管理端配置的平台模型名 |
| `prompt` | 是 | 提示词，最多 20,000 字符 |
| `image_ids` | 否 | 首帧 / 尾帧图片 file_id 数组，最多 2 张，按顺序生效 |
| `resolution` | 是 | `480P`、`1080P` |
| `duration` | 是 | 输出时长，3–45 的整数秒 |
| `ratio` | 是 | `21:9`、`16:9`、`4:3`、`1:1`、`3:4`、`9:16`；仅文生视频生效 |

图生视频时 `ratio` 仍需填写（平台必填字段），但不会发送给上游，输出画幅跟随首帧。

## 3 图片限制

图片只接受平台 `file_id`，校验规则见 [视频生成](README.md#3-参考媒体)。本模型的额外限制如下。

| 素材 | 数量 | 格式 | 限制 |
|---|---|---|---|
| 图片 | 最多 2 张 | JPEG / PNG / WEBP / HEIC / HEIF | 单张 ≤30MB |

首尾帧传同一张 `file_id` 时会被去重为 1 张，按只有首帧处理。

## 4 请求示例

文生视频：

```json
{
  "model": "Kling-V4.5-Preview",
  "prompt": "一只橘猫走过洒满阳光的木地板，侧面跟拍",
  "resolution": "1080P",
  "duration": 10,
  "ratio": "16:9"
}
```

首帧图生视频：

```json
{
  "model": "Kling-V4.5-Preview",
  "prompt": "让画面中的人物转头微笑",
  "image_ids": ["file_..."],
  "resolution": "1080P",
  "duration": 5,
  "ratio": "16:9"
}
```

首帧 + 尾帧：

```json
{
  "model": "Kling-V4.5-Preview",
  "prompt": "镜头缓缓推近，人物轻轻转头，最后停在侧脸",
  "image_ids": ["file_first...", "file_last..."],
  "resolution": "480P",
  "duration": 8,
  "ratio": "16:9"
}
```

## 5 响应

提交成功时返回任务 ID：

```json
{
  "code": "success",
  "taskId": "task_e629c5e8a37a614cf2289f650585aae4"
}
```

任务完成后返回 `taskId`、`status`、`kind`、`file_id` 与 `data`，格式见
[视频生成](README.md#5-响应)。`data.url` 是平台对象存储的签名地址，
`data.url_vendor` 是 APIMart 原始地址，`data.url_expires_at` 是签名失效时间；
过期后重新查询任务即可获取新签名，不需要重新生成。

## 6 错误与重试

参数、身份、模型配置或参考文件校验错误返回 4xx/503。上游明确拒绝受理时返回
HTTP 200 与 `code=fail`。提交结果不确定时任务保持 `processing`，超过 60 秒提交
确认窗口仍无法确认后转为 `failed` 并退款。

建议携带 `Idempotency-Key`，避免 SDK 超时重试导致重复提交。

## 7 计费

本模型按输出时长与分辨率档位计费：

```text
总积分 = duration × 每秒积分
```

| 输出分辨率 | 每秒积分 |
|---|---|
| 480P | 0.371 |
| 1080P | 1.390 |

- 首帧 / 尾帧图片不额外计费；
- 任务失败或取消时全额退回。

具体费率以管理端配置为准，也可通过 `/api/pricing` 获取。
