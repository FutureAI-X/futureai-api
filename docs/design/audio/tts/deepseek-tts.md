# DeepSeek TTS 模型设计

## 1. 模型配置

| 项 | 值 |
|---|---|
| 平台模型名 | `DeepSeek-TTS` |
| 模型类型 | `audio` |
| 绑定端点 | `/v1/audio/tts` |
| 供应商 | DeepSeek |
| 音频格式 | 固定 `wav` |
| Markdown 过滤 | 固定开启 |

DeepSeek 是同步流式接口，没有任务查询能力。平台采用后台提交：任务创建后由 goroutine 调用上游、读取完整音频并转存，完成后将任务置为终态。

## 2. 参数规格

```json
{
  "version": 1,
  "params": [
    {
      "key": "text",
      "widget": "textarea",
      "required": true,
      "max_length": 10000,
      "count_mode": "cjk_weighted"
    },
    {
      "key": "voice",
      "widget": "voice",
      "required": false,
      "voice_types": ["builtin"],
      "options": ["stella", "tide"],
      "default": {
        "type": "builtin",
        "id": "stella"
      }
    }
  ]
}
```

`count_mode` 使用 `cjk_weighted`：汉字计 2 个字符，其他字符计 1 个。DeepSeek 的计费口径与此一致。不能使用 `gbk_bytes`，因为标点、假名等字符的字节数可能与 DeepSeek 的口径不同。

## 3. 上游映射

| 平台 | DeepSeek |
|---|---|
| 接口 | `POST https://api.deepseek.com/v1/tools/tts` |
| 认证 | `Authorization: Bearer <API Key>` |
| 文本 | `text` |
| 音色 | `voice_id` |
| 格式 | 固定 `wav` |
| Markdown | 固定 `true` |

上游请求示例：

```json
{
  "text": "你好，我是 DeepSeek。",
  "voice_id": "stella",
  "format": "wav",
  "filter_markdown": true
}
```

成功时以 `audio/wav` 流式返回音频。适配器需要校验响应类型，不能把 JSON 错误体当作音频写出。

## 4. 内置音色

| 平台 `voice.id` | 名称 | 说明 |
|---|---|---|
| `stella` | 海星 | 女声，默认 |
| `tide` | 暗潮 | 男声 |

内置音色直接写在参数规格的 `options` 中，不建立单独的音色表，也不提供音色查询接口。

## 5. 上游限制

DeepSeek 的限制如下：

- 单次最多 10000 个计费字符；
- 请求体最大 64 KiB；
- 单次最多返回 30 分钟音频；
- 每个账号最多 50 个并发请求；
- 不支持调节语速；
- 不支持中断后续传。

平台侧参数规格的 `max_length` 与计费口径必须与这些限制保持一致。

## 6. 错误映射

DeepSeek 的提交错误转换为任务失败原因。

| 上游 | 平台 `error.code` |
|---|---|
| 400 无可朗读文本 | `invalid_parameter` |
| 400 `Content Exists Risk` | `content_policy_violation` |
| 429 并发超限 | `service_unavailable` |
| 503 服务繁忙 | `service_unavailable` |
| 504 合成超时 | `generation_timeout` |
| 其他 5xx | `upstream_failed` |

任务失败时全额退款。

## 7. 流式读取与超时

DeepSeek 的成功响应是音频流，适配器不能把整个响应读入内存后再返回。平台使用流式读取器，边读边写入结果存储。

出站调用的限制如下。

| 项 | 取值 |
|---|---|
| 等待响应头超时 | 60 秒 |
| 读取空闲超时 | 60 秒 |
| 整体处理超时 | 40 分钟 |
| 最大音频字节数 | 按模型配置，超过后任务失败并退款 |

通用出站客户端的 8MB 响应体上限不适用于音频流，需要专用的流式读取路径。

## 8. 并发

DeepSeek 每个账号最多 50 个并发请求。平台所有用户共用同一供应商账号，需要按供应商维度限制并发。

任务排队等待并发位。超过整体截止时间仍未开始上游调用的任务失败并退款。

## 9. 测试要点

- 成功路径：`wav` 音频流完整读取并转存，任务完成；
- 内容审核：上游返回 `Content Exists Risk`，任务失败并退款；
- 并发超限：上游返回 429，任务失败并退款；
- 服务繁忙与超时：上游返回 503 / 504，任务失败并退款；
- 响应中断：音频流中途断开，任务失败并退款；
- 计费口径：纯中文、中英混合、数字、空格、标点与 emoji 的计费字符；
- 默认音色：省略 `voice` 时使用 `stella`；
- 幂等：相同 `Idempotency-Key` 重复提交只创建一次任务。
