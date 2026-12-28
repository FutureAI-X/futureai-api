# 查询任务

`GET /v1/tasks/:task_id`

查询本人提交的图像、视频或音频任务。请求需要 `Authorization: Bearer sk-...`，只能查询当前 API Key 所属用户的任务。查询他人任务返回 `403`。

## 1 响应

图像任务完成时返回 `file_id` 与结果地址：

```json
{
  "taskId": "task_e629c5e8a37a614cf2289f650585aae4",
  "status": "completed",
  "kind": "image",
  "file_id": "file_6d41e4bf9a4bfac7b1ff97d7.png",
  "data": {
    "url": "https://futureaiapi.com/v1/images/get/file_6d41e4bf9a4bfac7b1ff97d7.png",
    "url_expires_at": "2026-11-08T12:00:00Z",
    "url_vendor": "https://upstream.example.com/generated.png"
  },
  "error": null
}
```

视频任务完成时只返回 `taskId`、`status` 与 `data.url`：

```json
{
  "taskId": "task_e629c5e8a37a614cf2289f650585aae4",
  "status": "completed",
  "kind": "video",
  "data": {
    "url": "https://files.metaso.cn/api/minimax/v2/video_generation/..."
  },
  "error": null
}
```

音频任务完成时返回 `file_id` 与 COS 预签名地址，`data` 额外包含音频元数据：

```json
{
  "taskId": "task_e629c5e8a37a614cf2289f650585aae4",
  "status": "completed",
  "kind": "audio",
  "file_id": "file_6d41e4bf9a4bfac7b1ff97d7.wav",
  "data": {
    "url": "https://...cos.../result/audio/file_6d41e4bf9a4bfac7b1ff97d7.wav?...",
    "url_expires_at": "2026-12-01T12:00:00Z",
    "content_type": "audio/wav",
    "duration_ms": 12345,
    "size_bytes": 592560,
    "format": "wav"
  },
  "error": null
}
```

任务失败时，`data` 固定为 `null`，错误信息放在顶层 `error`：

```json
{
  "taskId": "task_e629c5e8a37a614cf2289f650585aae4",
  "status": "failed",
  "kind": "image",
  "data": null,
  "error": {
    "code": "vendor_rejected",
    "message": "上游拒绝受理，积分已退回"
  }
}
```

处理中时 `data` 与 `error` 都是 `null`。

## 2 任务状态

`status` 只有三种取值。

| 状态 | 终态 | 含义 | 积分 |
|---|---|---|---|
| `processing` | 否 | 提交中、生成中或结果确认中 | 已扣 |
| `completed` | 是 | 生成完成，结果在 `data` 里 | 已扣 |
| `failed` | 是 | 失败，已退款；原因在 `error` 里 | 已退 |

只有 `completed` 时 `data` 才有值。`processing` 表示任务仍在推进，应按响应里的 `poll_after_ms` 继续轮询；不要自己按固定时长判断任务失败。视频任务按提交时计算的积分扣费，失败或取消时全额退款。

MOSS 是同步接口，由平台后台提交，任务在生成期间显示为 `processing`。任何失败都会直接转为 `failed` 并退款。

### 2.1 轮询提示字段

`processing` 响应额外返回：

| 字段 | 说明 |
|---|---|
| `kind` | 任务类型：`image` / `video` / `audio` / `text` |
| `poll_after_ms` | 建议的下次轮询间隔（毫秒）；按任务类型与已用时长计算 |
| `deadline_at` | 平台放弃并退款的时间（RFC3339） |
| `progress` | 上游进度 0–100；部分供应商不提供，省略 |

示例：

```json
{
  "taskId": "task_...",
  "status": "processing",
  "kind": "video",
  "progress": 35,
  "poll_after_ms": 10000,
  "deadline_at": "2026-11-27T12:00:00Z",
  "data": null,
  "error": null
}
```

`completed` / `failed` 也返回 `kind`，但不返回轮询提示。

## 3 结果字段

图像任务的 `data` 字段如下。

| 字段 | 说明 |
|---|---|
| `data.url` | 可直接下载的地址。有 `file_id` 时为对象存储签名地址；多结果模型为第 1 张 |
| `data.urls` | 多结果模型（Midjourney）返回的全部图片地址数组，与上游顺序一致；单结果模型不返回 |
| `data.url_expires_at` | 签名地址的失效时间（多结果时为最早的失效时间）。过期后重新查询任务即可 |
| `data.url_vendor` | 上游供应商返回的第 1 张原始地址，始终保留 |
| `data.urls_vendor` | 多结果模型返回的全部上游原始地址；单结果模型不返回 |
| `data.usage` | 部分模型返回的实际用量 |

多结果任务的顶层响应额外返回 `file_ids` 数组（与 `data.urls` 顺序一致），`file_id` 仍为第 1 张。`data.urls` 中某张转存失败时，该位置回落到对应的上游原始地址。

签名地址不可用时会回落到应用代理地址 `{PUBLIC_BASE_URL}/v1/images/get/{file_id}`。若 `PUBLIC_BASE_URL` 未配置或非法，则回落到上游原始地址。

视频结果分两种：

- 转存的模型（如 MAGI-2）：转存成功时 `data.url` 是平台对象存储签名地址，`data.url_vendor` 是上游原始地址，`data.url_expires_at` 是签名失效时间；过期后重新查询任务即可获取新签名。转存失败时任务仍按完成处理，`data.url` 回落到上游原始地址，此时没有 `file_id`；
- 未转存的模型（如 MiniMax-H3）：`data.url` 是上游限时下载地址，没有 `file_id` 与 `url_vendor`，过期后需要重新生成任务。

## 4 超时与失败原因

平台不会让任务无限停留在 `processing`：

| 场景 | 时限 |
|---|---|
| 异步提交确认 | 创建后 60 秒 |
| 图片结果确认 | 创建后 60 分钟 |
| MOSS 同步生成 | 创建后 15 分钟 |
| 视频结果确认 | 创建后 180 分钟 |
| 音频任务确认 | 创建后 40 分钟 |

到达截止时间仍未完成的任务会转为 `failed` 并退款。`error.code` 取值如下。

| code | 含义 |
|---|---|
| `vendor_rejected` | 上游明确拒绝受理 |
| `submit_timeout` | 提交结果超时未确认 |
| `query_timeout` | 结果确认超时 |
| `cancelled` | 上游取消 |
| `upstream_failed` | 上游返回失败 |
| `content_policy_violation` | 内容审核未通过 |
| `invalid_parameter` | 上游参数不受支持 |
| `invalid_media` | 参考图格式或内容无效 |
| `media_unreachable` | 参考图无法访问 |
| `generation_timeout` | 生成超时 |
| `service_unavailable` | 上游服务繁忙 |
| `result_unavailable` | 上游报告完成但没有可用结果 |
| `internal_error` | 平台内部错误 |
| `task_failed` | 历史任务缺少具体原因时的兜底值 |

`error.message` 是面向用户的说明，已经包含“积分已退回”等处理结果；调用方可以直接展示，不建议再拼接上游原文。`failed` 表示积分已退还，调用方不需要再轮询。
