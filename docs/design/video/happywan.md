# APIMart 视频设计（HappyWan / HappyWan Prime）

> 本文描述 APIMart 供应商版实现。METASO 供应商版 HappyWan 见
> [METASO 视频设计（HappyWan）](metaso-happywan.md)，二者是不同的平台模型，可并存。

## 1 范围

本文说明平台模型 `HappyWan` 与 `HappyWan Prime` 的内部实现。通用视频链路见
[视频生成链路设计](README.md)，调用方文档见 [客户端文档](../../api/video/happywan.md)。

两款模型只开放**参考生视频**：`image_ids` 中的图片一律是参考图，不做首帧/尾帧；
视频与音频参考也按同一模式提交。没有参考素材时按 `auto` 提交，即文生视频。
本期不开放视频编辑（`edit`）和视频延长（`extend`）。

## 2 供应商与端点

APIMart 使用异步任务接口。平台提交后拿到上游 `task_id`，再由对账循环轮询任务状态。
图像与视频共用同一个 APIMart 供应商配置与查询端点。

| 项目 | 值 |
|---|---|
| 供应商名称 | `apimart` |
| Base URL | APIMart API 地址 |
| 提交路径 | `/v1/videos/generations` |
| 查询路径 | `/v1/tasks/{task_id}` |
| 认证 | `Authorization: Bearer <API Key>` |
| 供应商模型 ID | `happywan` / `happywan-prime` |
| 平台模型名 | 管理端自行配置（示例 `HappyWan`、`HappyWan Prime`） |

供应商规格按**供应商模型 ID** 登记（`supplier/apimart.go` 的 `apimartVideoModels`）。
平台模型名是管理端自由配置的对外别名，只要把平台模型映射到 `happywan` 或
`happywan-prime` 即可；未登记的供应商模型会 fail-closed 拒绝。

## 3 能力声明

本模型固定为参考模式，参数约束全部由 `models.param_spec` 表达。

| 公开字段 | 内部字段 | 说明 |
|---|---|---|
| `model` | `Model` | 平台模型名（管理端配置的对外别名） |
| `prompt` | `Prompt` | 提示词，最多 20,000 字符 |
| `image_ids` | `ImageURLs` | 解析后的参考图签名 URL，0–50 张 |
| `video_ids` | `VideoURLs` | 解析后的参考视频签名 URL，0–10 段 |
| `audio_ids` | `AudioURLs` | 解析后的参考音频签名 URL，0–10 段 |
| `resolution` | `Resolution` | `480P`、`720P`、`1080P` |
| `duration` | `Duration` | 输出时长，2–45 整数秒 |
| `ratio` | `Ratio` | 固定比例或 `adaptive` |

所有图片一律作为参考图，不会被当作首帧或尾帧。

## 4 入参校验

控制器按 `param_spec` 校验标量与参考媒体（见 [视频参数规格](params/README.md)）。
供应商侧再做三项兜底，防止管理端规格配错后按错误档位计费：

- 供应商模型 ID 未在 `apimartVideoModels` 登记 → 拒绝；
- `resolution` 不在模型规格的分辨率映射中 → 拒绝；
- `ratio` 为空 → 拒绝；`adaptive` 由模型的 `allowAdaptive` 决定，HappyWan 开放。

这些检查在任务创建后才会触发，控制器按 `FailureRejected` 失败并全额退款。
正常配置下不会出现。

## 5 请求体转换

`buildAPIMartVideoRequest` 按供应商模型 ID 选择规格，并显式写入所有带默认值的字段，
不依赖上游默认行为：

| 上游字段 | 值 |
|---|---|
| `model` | 供应商模型 ID `happywan` / `happywan-prime` |
| `prompt` | 调用方提示词 |
| `duration` | 调用方时长（2–45） |
| `resolution` | 平台档位原样大写透传：`480P` / `720P` / `1080P` |
| `aspect_ratio` | 调用方比例，允许 `adaptive` |
| `audio` | 固定 `true` |
| `nsfw_check` | 固定 `false` |
| `watermark` | 固定 `false` |
| `omni_reference_task_type` | 有任意参考素材时为 `reference`，否则为 `auto` |
| `generation_type` | 有图片且按参考模式提交时为 `reference` |
| `image_urls` / `video_urls` / `audio_urls` | 非空时写入 |

参考素材为空时不写对应数组：这表示「没有该输入」，不是一个有默认值的参数。

HappyWan 与 MAGI-2 的字段差异：

- 音轨字段名是 `audio`，不是 `generate_audio`；
- 纯图片参考必须显式写 `generation_type: "reference"`，否则上游返回 HTTP 400
  （`needs reference inputs`）；
- 不发送 `seed`；
- 支持 `adaptive`。

以下字段不发送：

- `seed`：HappyWan 文档建议省略或传 `-1`，平台选择省略；
- `return_last_frame`、`image_with_roles`：本期不开放；
- `prompt_extend`、`file_url`、`link_url`、`output_format` 等文档明确不兼容的字段；
- 请求头不传 `Idempotency-Key` 与 `X-APIMart-Response-Version`，保持
  `HTTP 200 + data[].task_id` 的返回格式。

## 6 提交方式与超时

`VideoGenerate` 使用 `common.OutboundHTTPClient`，提交超时为包级 `SubmitTimeout`。
失败性质、任务查询、失败原因映射与 [MAGI-2](magi-2.md) 完全一致：

| 场景 | 失败性质 | 处理 |
|---|---|---|
| 4xx、业务 `code` 不是 200、参数兜底拒绝、请求未发出 | `FailureRejected` | 转 `failed` 并退款 |
| 5xx、意外 202、超时、连接中断、响应读取/解析失败 | `FailureUnknown` | 保持 `processing`，超过提交确认窗口后转 `failed` 并退款 |
| 缺少任务 ID | `FailureUnknown` | 同上 |

成功时写入的供应商响应为：

```json
{ "taskId": "task_xxx", "kind": "video" }
```

`kind` 是对账循环区分图像/视频结果的唯一依据。

## 7 任务状态与结果转存

`TaskQuery` 从 `vendor_response` 读取 `kind`，视频任务解析
`data.result.videos[0].url`。`url` 兼容字符串与字符串数组两种上游形态。

| 上游状态 | 平台状态 |
|---|---|
| `pending` / `processing` | 保持 `processing` |
| `completed` | `completed`，`Kind=video` |
| `failed` / `cancelled` | `failed` / `cancelled` |
| 查询失败、HTTP 非 200、未识别状态 | `call_fail`，保持 `processing` |

失败原因沿用 `supplier/apimart.go` 中的 `apimartFailureReasons`，与图像侧同一张表。
上游原文只写入 `query_response`，不透传给调用方。

结果转存规则与 MAGI-2 相同：APIMart 的成片地址在国内可能不可达，视频结果会优先
转存到平台对象存储；转存成功时 `data.url` 是签名地址，`data.url_vendor` 保留
APIMart 原始地址，`file_id` 指向结果文件。转存失败时任务仍按完成处理，回落到上游
原始地址。

## 8 计费

上游按「实际输出视频时长 + 输入视频总时长」收费。平台侧按同一口径配置：

- `base_credits_per_request = 0`；
- `image_credits_per_item`、`audio_credits_per_item` 为 `0`；
- `input_video_credits_per_second` = 视频输入每秒积分；
- `output_credits_per_second_no_ref` = `output_credits_per_second_with_ref` =
  视频输出每秒积分。

平台公式：

```text
总积分 = Σ ceil(每个视频时长秒) × 输入每秒积分 + duration × 输出每秒积分
```

参考图片与参考音频不额外计费；文生视频没有输入视频，只收输出费用。
任务失败或取消时全额退回。

HappyWan 与 HappyWan Prime 的输入、输出单价不同，需要分别配置两条视频计费规则。
费率按积分业务精度（3 位小数）录入；上游给出的 4 位价格由管理端先做四舍五入。

## 9 配置

两个平台模型各自配置：

| 配置项 | HappyWan | HappyWan Prime |
|---|---|---|
| 供应商名称 | `apimart` | `apimart` |
| 供应商模型 ID | `happywan` | `happywan-prime` |
| 平台模型名 | 自行配置 | 自行配置 |
| 模型类型 | `video` | `video` |
| 端点 | `/v1/videos/generations` | `/v1/videos/generations` |
| 参数规格 | 同一份（分辨率 480P/720P/1080P） | 同一份 |
| 计费规则 | 三个分辨率档位 | 三个分辨率档位 |

`param_spec` 通过管理端参数规格接口粘贴（视频侧没有种子机制）：

```json
{
  "version": 1,
  "params": [
    {
      "key": "prompt",
      "widget": "textarea",
      "label": "提示词",
      "group": "basic",
      "required": true,
      "max_length": 20000,
      "count_mode": "codepoint"
    },
    {
      "key": "resolution",
      "widget": "segmented",
      "label": "分辨率",
      "group": "basic",
      "required": true,
      "options": ["480P", "720P", "1080P"]
    },
    {
      "key": "duration",
      "widget": "number",
      "label": "时长（秒）",
      "group": "basic",
      "required": true,
      "min": 2,
      "max": 45,
      "step": 1,
      "integer": true
    },
    {
      "key": "ratio",
      "widget": "segmented",
      "label": "画面比例",
      "group": "basic",
      "required": true,
      "options": ["21:9", "16:9", "4:3", "1:1", "3:4", "9:16", "adaptive"]
    },
    {
      "key": "images",
      "path": "image_ids",
      "widget": "ref_images",
      "label": "参考图片",
      "hint": "所有图片均作为参考图，不会被当作首帧或尾帧",
      "group": "reference",
      "max_count": 50,
      "allowed_mime_types": ["image/jpeg", "image/png", "image/webp", "image/heic", "image/heif"],
      "max_file_bytes": 31457280,
      "aspect_ratio": { "min": 0.125, "max": 8 },
      "dimensions": { "min": 240, "max": 8000 }
    },
    {
      "key": "videos",
      "path": "video_ids",
      "widget": "ref_videos",
      "label": "参考视频",
      "group": "reference",
      "max_count": 10,
      "allowed_mime_types": ["video/mp4", "video/quicktime"],
      "max_file_bytes": 209715200,
      "duration_seconds": { "min": 2, "max": 45 },
      "max_total_duration_seconds": 45,
      "aspect_ratio": { "min": 0.125, "max": 8 },
      "dimensions": { "min": 240, "max": 4096 },
      "fps": { "min": 24, "max": 60 },
      "video_codecs": ["h264", "hevc"],
      "audio_codecs": ["aac", "mp3"]
    },
    {
      "key": "audios",
      "path": "audio_ids",
      "widget": "ref_audios",
      "label": "参考音频",
      "group": "reference",
      "max_count": 10,
      "allowed_mime_types": ["audio/wav", "audio/mpeg"],
      "max_file_bytes": 15728640,
      "duration_seconds": { "min": 2, "max": 45 },
      "max_total_duration_seconds": 45
    }
  ]
}
```

分辨率集合必须与计费价目表一致（管理端保存时交叉校验），否则请求会被 fail-closed 拒绝。

## 10 代码与测试

| 内容 | 位置 |
|---|---|
| 供应商实现 | `supplier/apimart.go`（`apimartVideoModels`、`buildAPIMartVideoRequest`、`VideoGenerate`、`TaskQuery`） |
| 供应商单元测试 | `supplier/apimart_test.go` |
| 控制器与参考文件解析 | `controller/video.go` |
| 计费计算 | `controller/video_billing.go` |
| 参数规格解析与校验 | `videoparam/` |
| 任务状态与对账 | `model/task.go`、`controller/image.go` |
