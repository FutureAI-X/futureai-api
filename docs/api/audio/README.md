# 语音合成

`POST /v1/audio/tts`

语音合成采用异步任务：提交返回 `taskId`，完成后通过 `GET /v1/tasks/:task_id` 获取音频地址。

## 1 认证与限流

请求需要携带 API Key。认证方式、限流参数与常见状态码见 [客户端 API](../README.md)。

## 2 请求字段

请求体只接受下表字段。

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `model` | string | 是 | 平台模型名 |
| `text` | string | 是 | 待朗读文本 |
| `voice` | object | 否 | 音色；省略时使用模型默认音色 |

示例：

```json
{
  "model": "DeepSeek-TTS",
  "text": "你好，我是 DeepSeek。",
  "voice": {
    "type": "builtin",
    "id": "stella"
  }
}
```

## 3 voice 结构

`voice` 是带类型判别的对象。

| 字段 | 类型 | 说明 |
|---|---|---|
| `type` | string | `builtin` 或 `custom` |
| `id` | string | `builtin` 为模型内置音色 ID；`custom` 为平台自定义音色 ID |

内置音色直接使用模型 `param_spec` 中的 `options`，不需要额外查询接口：

```json
{ "type": "builtin", "id": "stella" }
```

自定义音色先通过独立接口上传创建，目前尚未开放，提交 `custom` 返回 400：

```json
{ "type": "custom", "id": "cv_..." }
```

省略 `voice` 时使用模型规格里的默认音色。`type` 或 `id` 不在模型支持范围内返回 400。

## 4 固定行为

音频格式固定为 `wav`，朗读前固定去除 Markdown 格式。这两个行为不出现在请求字段中。

## 5 响应

提交成功：

```json
{
  "code": "success",
  "taskId": "task_e629c5e8a37a614cf2289f650585aae4"
}
```

任务完成后，`GET /v1/tasks/:task_id` 返回 `kind=audio`、`file_id` 与 COS 预签名下载地址：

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

签名地址过期后重新查询任务即可。任务失败时 `status=failed`，`error` 给出失败原因，积分已退回。

## 6 错误

参数错误沿用现有生成接口结构：

```json
{
  "code": "fail",
  "error_code": "PARAM_UNSUPPORTED_VALUE",
  "param": "voice",
  "message": "voice.id 不在模型支持的内置音色中"
}
```

常见任务失败原因：

| `error.code` | 含义 |
|---|---|
| `content_policy_violation` | 文本未通过内容审核 |
| `invalid_parameter` | 请求参数不受支持 |
| `generation_timeout` | 合成超时 |
| `service_unavailable` | 上游服务繁忙 |
| `upstream_failed` | 上游合成失败 |
| `result_unavailable` | 上游返回的音频无效 |

## 7 计费

语音合成按计费字符收费。DeepSeek 使用 `cjk_weighted` 口径：汉字算 2 个字符，其他字符算 1 个。

```text
积分 = max(最低积分, max(0, 计费字符 - 免费字符) / 1000 × 每千字符积分)
```

具体费率由管理端配置，可通过 `GET /api/pricing` 获取。

## 8 幂等

提交时支持 `Idempotency-Key` 请求头。同一用户使用相同键重复提交只创建一次任务，返回首次的 `taskId`。规则见 [客户端 API](../README.md#4-幂等键)。

## 9 模型

当前接入 DeepSeek 内置音色 `stella` / `tide`。模型实现细节见 [DeepSeek TTS 模型设计](../../design/audio/tts/deepseek-tts.md)。
