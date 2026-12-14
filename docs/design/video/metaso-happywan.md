# METASO 视频设计（HappyWan）

## 1 范围

本文说明平台模型 HappyWan（Metaso 供应商版）的内部实现。通用视频链路见
[视频生成链路设计](README.md)，调用方文档见 [客户端文档](../../api/video/metaso-happywan.md)。

本模型与 [APIMart 版 HappyWan](happywan.md) 并存，二者是不同的平台模型（管理端配置
不同的平台模型名），只是复用同一个供应商模型 ID `happywan`。

本模型只开放**参考生视频**：`image_ids` 中的图片一律是参考图，不做首帧/尾帧；
视频与音频参考也按同一模式提交。没有参考素材时按文生视频提交。不开放首尾帧、
单尾帧、视频编辑与视频延长。

## 2 供应商与端点

复用 METASO 供应商及 MiniMax-H3 的创建与查询端点，详见
[METASO 视频设计（MiniMax-H3）](minimax-h3.md)。

| 项目 | 值 |
|---|---|
| 供应商名称 | `metaso` |
| Base URL | `https://metaso.cn/api/minimax/v2` |
| 提交路径 | `/video_generation` |
| 查询路径 | `/query/video_generation/{task_id}` |
| 认证 | `Authorization: Bearer <API Key>` |
| 供应商模型 ID | `happywan` |
| 平台模型名 | 管理端自行配置（需与 APIMart 版区分） |

供应商规格按**供应商模型 ID** 登记（`supplier/metaso.go` 的 `metasoVideoModels`）。
平台模型名是管理端自由配置的对外别名；未登记的供应商模型 ID 会 fail-closed 拒绝。

## 3 能力声明

公开字段与内部字段的对应关系如下。

| 公开字段 | 内部字段 | 说明 |
|---|---|---|
| `model` | `Model` | 平台模型名，用于配置路由 |
| `prompt` | `Prompt` | 提示词，最多 25,000 字符 |
| `image_ids` | `ImageURLs` | 解析后的参考图签名 URL，0–50 张 |
| `video_ids` | `VideoURLs` | 解析后的参考视频签名 URL，0–10 段 |
| `audio_ids` | `AudioURLs` | 解析后的参考音频签名 URL，0–10 段 |
| `resolution` | `Resolution` | `480P`、`720P`、`1080P` |
| `duration` | `Duration` | 输出时长，2–45 整数秒 |
| `ratio` | `Ratio` | 固定比例或 `adaptive` |

所有图片一律作为参考图，不会被当作首帧或尾帧。

## 4 入参校验

控制器按 `param_spec` 校验标量与参考媒体（见 [视频参数规格](params/README.md)）。
供应商侧再做四类兜底，防止管理端规格配错后按错误参数提交：

- 供应商模型 ID 未在 `metasoVideoModels` 登记 → 拒绝；
- `resolution` 不在模型规格的分辨率映射中 → 拒绝；
- `ratio` 不在模型允许的比例集合中 → 拒绝（`adaptive` 大小写不敏感归一化为小写）；
- `duration` 不在 2–45 秒范围内 → 拒绝。

这些检查在请求发出前完成，控制器按 `FailureRejected` 失败并全额退款，不会产生上游请求。

## 5 请求体转换

`buildVideoRequest` 按供应商模型 ID 选择规格，`content` 组装顺序与 MiniMax-H3 相同：

1. `text`：调用方提示词；
2. `image_url`：每个参考图 URL，`role=reference_image`；
3. `video_url`：每个参考视频 URL，`role=reference_video`；
4. `audio_url`：每个参考音频 URL，`role=reference_audio`。

HappyWan 请求体字段：

| 上游字段 | 值 |
|---|---|
| `model` | 供应商模型 ID `happywan` |
| `content` | 上述 `content` 数组 |
| `resolution` | 平台档位转小写：`480P` / `720P` / `1080P` → `480p` / `720p` / `1080p` |
| `duration` | 调用方时长（2–45 整数） |
| `ratio` | 调用方比例，允许 `adaptive` |
| `aigc_watermark` | 固定 `false`（显式下发） |
| `model_parameters.generate_audio` | 固定 `true`（显式下发） |
| `model_parameters.output_format` | 固定 `mp4`（显式下发） |
| `generate_tail_frame` | 固定 `false`（显式下发） |

以下字段不发送：

- `fast_mode`：HappyWan 不支持该字段，请求体完全省略（MiniMax-H3 仍固定下发 `false`）；
- `model_parameters.seed`：平台无种子字段，保持随机；
- `callback_url`：平台使用对账循环轮询，不依赖回调。

HappyWan 与 MiniMax-H3 的规格差异全部收敛在 `metasoVideoModels`：
分辨率映射、比例集合、时长范围、是否下发 `fast_mode`、是否显式锁定默认字段。

## 6 提交方式与超时

`VideoGenerate` 使用 `common.OutboundHTTPClient`，提交超时为包级 `SubmitTimeout`。
失败性质、任务查询与 [MiniMax-H3](minimax-h3.md) 完全一致：

| 场景 | 失败性质 | 处理 |
|---|---|---|
| 4xx、明确错误体、参数兜底拒绝、请求未发出 | `FailureRejected` | 转 `failed` 并退款 |
| 5xx、超时、连接中断、响应读取/解析失败、缺少任务 ID | `FailureUnknown` | 保持 `processing`，超过提交确认窗口后转 `failed` 并退款 |

## 7 任务状态与结果

`TaskQuery` 复用 Metaso 查询接口与状态映射：

| 上游状态 | 平台状态 |
|---|---|
| `queued` / `running` | 保持 `processing` |
| `succeeded` | `completed`，`Kind=video` |
| `failed` / `cancelled` | `failed` / `cancelled` |
| 查询失败、HTTP 非 200、未识别状态 | `call_fail`，保持 `processing` |

结果不转存，与 MiniMax-H3 一致：对外只返回 `taskId`、`status` 与 `data.url`，
`data.url` 是上游限时下载地址，没有 `file_id` 与 `url_vendor`。

## 8 计费

上游按视频输入与视频输出每秒同价计费，有/无参考视频同价。平台侧按同一口径配置：

- `base_credits_per_request = 0`；
- `image_credits_per_item`、`audio_credits_per_item` 为 `0`；
- `input_video_credits_per_second` = 该分辨率每秒积分；
- `output_credits_per_second_no_ref` = `output_credits_per_second_with_ref` = 该分辨率每秒积分。

三个分辨率档位（积分/秒，费率均为 3 位小数，符合平台精度）：

| 分辨率 | 视频输入 | 视频输出 |
|---|---|---|
| `480P` | 0.126 | 0.126 |
| `720P` | 0.245 | 0.245 |
| `1080P` | 0.491 | 0.491 |

平台公式：

```text
总积分 = Σ ceil(每个视频时长秒) × 输入每秒积分 + duration × 输出每秒积分
```

参考图片与参考音频不额外计费；文生视频没有输入视频，只收输出费用。
任务失败或取消时全额退回。

## 9 配置

管理端新增一个平台模型（与 APIMart 版 HappyWan 用不同模型名区分）：

| 配置项 | 值 |
|---|---|
| 供应商名称 | `metaso` |
| 供应商模型 ID | `happywan` |
| 平台模型名 | 自行配置（例如 `HappyWan-Metaso`） |
| 模型类型 | `video` |
| 端点 | `/v1/videos/generations` |
| 参数规格 | 见下方 `param_spec` |
| 计费规则 | 三个分辨率档位，见第 8 章 |

`param_spec`：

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
      "max_length": 25000,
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

单类数量上限之和为 70，天然满足上游总素材 ≤70 的限制，不需要额外的总量校验。
分辨率集合必须与计费价目表一致（管理端保存时交叉校验），否则请求会被 fail-closed 拒绝。

## 10 代码与测试

| 内容 | 位置 |
|---|---|
| 供应商实现 | `supplier/metaso.go`（`metasoVideoModels`、`buildVideoRequest`、`VideoGenerate`、`TaskQuery`） |
| 供应商单元测试 | `supplier/metaso_test.go` |
| 控制器与参考文件解析 | `controller/video.go` |
| 计费计算 | `controller/video_billing.go` |
| 参数规格解析与校验 | `videoparam/` |
| 任务状态与对账 | `model/task.go`、`controller/image.go` |
