# 查询模型列表

`GET /v1/models`

返回当前可用的模型列表。请求需要 `Authorization: Bearer sk-...`。

## 1 响应

```json
{
  "object": "list",
  "param_spec_version": 1,
  "data": [
    {
      "id": "DeepSeek-TTS",
      "object": "model",
      "owned_by": "futureai-api",
      "type": "tts",
      "param_spec": {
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
            "default": { "type": "builtin", "id": "stella" }
          }
        ]
      }
    },
    {
      "id": "gpt-image-2",
      "object": "model",
      "owned_by": "futureai-api",
      "type": "image",
      "param_spec": {
        "params": [
          {
            "key": "prompt",
            "widget": "textarea",
            "required": true,
            "max_length": 2000
          }
        ]
      }
    }
  ]
}
```

`param_spec_version` 表示服务端支持参数规格，当前为 `1`。图像、视频与语音合成模型额外带有 `param_spec`，描述该模型接受的参数与限制；未配置时值为 `null`，调用方应将该模型视为暂不可用。语音识别模型暂不输出该字段。

模型按管理端配置的展示顺序返回；未手动排序时按「开发者 → 模型名 → ID」排序。客户端可以直接按响应顺序展示。

`param_spec` 的完整结构、控件类型与校验规则：图像模型见 [图像参数规格](../../design/image/params/README.md)，视频模型见 [视频参数规格](../../design/video/params/README.md)，语音合成模型见 [语音合成链路设计](../../design/audio/tts/README.md)。

`type` 是 OpenAI 规范外的附加字段，供调用方区分模型能力。取值如下。

| 取值 | 含义 |
|---|---|
| `image` | 图像生成 |
| `video` | 视频生成 |
| `tts` | 语音合成 |
| `asr` | 语音识别 |

标准 OpenAI 客户端会忽略 `type` 字段。选择模型后，按对应模型文档传参：

- 图像模型见 [图像生成](../image/README.md)；
- 视频模型见 [视频生成](../video/README.md)；
- 语音合成模型见 [语音合成链路设计](../../design/audio/tts/README.md)。
