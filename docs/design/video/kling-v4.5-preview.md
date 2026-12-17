# APIMart 视频设计（Kling V4.5 Preview）

## 1 范围

本文说明平台模型 `Kling-V4.5-Preview` 的内部实现。通用视频链路见
[视频生成链路设计](README.md)，调用方文档见 [客户端文档](../../api/video/kling-v4.5-preview.md)。

模型支持文生视频与首帧/尾帧图生视频：

- 没有图片：文生视频，按 `ratio` 下发 `aspect_ratio`；
- 1 张图片：作为首帧；
- 2 张图片：第 1 张首帧，第 2 张尾帧；
- 不支持视频与音频参考，不开放视频编辑与延长。

声音与画面一起生成，输出始终带音轨，上游没有音轨开关。

## 2 供应商与端点

APIMart 使用异步任务接口，与 MAGI-2 / HappyWan 共用同一个 APIMart 供应商配置与查询端点。

| 项目 | 值 |
|---|---|
| 供应商名称 | `apimart` |
| Base URL | APIMart API 地址 |
| 提交路径 | `/v1/videos/generations` |
| 查询路径 | `/v1/tasks/{task_id}` |
| 认证 | `Authorization: Bearer <API Key>` |
| 供应商模型 ID | `kling-v4.5-preview` |
| 平台模型名 | 管理端自行配置（示例 `Kling-V4.5-Preview`） |

供应商规格按供应商模型 ID 登记在 `supplier/apimart.go` 的 `apimartVideoModels`，
未登记的供应商模型会 fail-closed 拒绝。

## 3 能力声明

参数约束由 `models.param_spec` 表达。

| 公开字段 | 内部字段 | 说明 |
|---|---|---|
| `model` | `Model` | 平台模型名（管理端配置的对外别名） |
| `prompt` | `Prompt` | 提示词，最多 20,000 字符 |
| `image_ids` | `ImageURLs` | 首帧 / 尾帧图片签名 URL，0–2 张，按顺序生效 |
| `resolution` | `Resolution` | `480P`、`1080P` |
| `duration` | `Duration` | 输出时长，3–45 整数秒 |
| `ratio` | `Ratio` | `21:9`、`16:9`、`4:3`、`1:1`、`3:4`、`9:16`；仅文生视频生效 |

`video_ids` 与 `audio_ids` 不开放：`param_spec` 中没有对应控件，控制器会静默清空，
不解析、不计费、不发送给上游。

## 4 入参校验

控制器按 `param_spec` 校验标量与图片（见 [视频参数规格](params/README.md)）。
供应商侧再做兜底，防止管理端规格配错后按错误档位计费或把不可用请求发到上游：

- 供应商模型 ID 未在 `apimartVideoModels` 登记 → 拒绝；
- `resolution` 不在 `480P` / `1080P` 中 → 拒绝；
- `ratio` 为空或为 `adaptive` → 拒绝（本模型不开放 adaptive）；
- 图片超过 2 张、或带视频/音频参考 → 拒绝。

这些检查在任务创建后才会触发，控制器按 `FailureRejected` 失败并全额退款。
正常配置下不会出现。

> 图片顺序即首尾帧角色。控制器 `dedupeVideoFileIDs` 去重并保持首次出现顺序，
> 因此 `image_ids[0]` 为首帧、`image_ids[1]` 为尾帧。同一张图重复出现会被去重为
> 1 张，按只有首帧处理。

## 5 请求体转换

`buildAPIMartVideoRequest` 按供应商模型 ID 选择规格。`apimartVideoModelSpec` 为
Kling 增加了两个开关：`firstLastFrame`（图片是首尾帧而非参考图）与
`aspectRatioTextOnly`（`aspect_ratio` 仅文生视频可用）。

| 上游字段 | 值 |
|---|---|
| `model` | 供应商模型 ID `kling-v4.5-preview` |
| `prompt` | 调用方提示词 |
| `duration` | 调用方时长（3–45） |
| `resolution` | 平台档位转小写：`480P` → `480p`、`1080P` → `1080p` |
| `aspect_ratio` | 仅无图片（文生视频）时写入 `ratio`；带图片时不发送 |
| `nsfw_check` | 固定 `false` |
| `image_urls` | 非空时写入，顺序为首帧、尾帧 |

以下字段不发送：

- `omni_reference_task_type`：Kling 文档没有该字段，由规格开关
  `omniReferenceTaskType` 控制，仅 MAGI-2 / HappyWan 发送；
- `generate_audio` / `audio`：上游没有音轨开关，输出始终带音轨；
- `seed`、`watermark`：文档未提供，规格中为 `nil`；
- `generation_type`：不是参考模式；
- `image_with_roles` / `first_frame_image` / `last_frame_image`：统一使用
  `image_urls`，不发送别名写法；
- 请求头不传 `Idempotency-Key` 与 `X-APIMart-Response-Version`，保持
  `HTTP 200 + data[].task_id` 的返回格式。

## 6 提交方式与超时

`VideoGenerate` 使用 `common.OutboundHTTPClient`，提交超时为包级 `SubmitTimeout`。
失败性质、任务查询与失败原因映射与 [MAGI-2](magi-2.md) 完全一致：

| 场景 | 失败性质 | 处理 |
|---|---|---|
| 4xx、业务 `code` 不是 200、参数兜底拒绝、请求未发出 | `FailureRejected` | 转 `failed` 并退款 |
| 5xx、意外 202、超时、连接中断、响应读取/解析失败 | `FailureUnknown` | 保持 `processing`，超过提交确认窗口后转 `failed` 并退款 |
| 缺少任务 ID | `FailureUnknown` | 同上 |

成功时写入的供应商响应为：

```json
{ "taskId": "task_xxx", "kind": "video" }
```

## 7 任务状态与结果转存

`TaskQuery` 从 `vendor_response` 读取 `kind=video`，解析
`data.result.videos[0].url`（兼容字符串与字符串数组）。状态映射与结果转存规则
与 [HappyWan](happywan.md) 一致：视频结果优先转存到平台对象存储；转存成功时
`data.url` 是签名地址，`data.url_vendor` 保留 APIMart 原始地址，`file_id` 指向
结果文件；转存失败时任务仍按完成处理，回落到上游原始地址。

失败原因沿用 `supplier/apimart.go` 中的 `apimartFailureReasons`。

## 8 计费

上游按输出视频秒数与分辨率档位收费。平台侧配置：

- `base_credits_per_request = 0`；
- `image_credits_per_item`、`image_free_items`、`audio_credits_per_item` 均为 `0`
  （首尾帧是输入形态，不是参考图，不计费）；
- `input_video_credits_per_second = 0`（不支持参考视频）；
- 输出费率按分辨率档位配置，`output_credits_per_second_no_ref` 与
  `output_credits_per_second_with_ref` 填同一值：

| 分辨率 | 上游价格（积分/秒） | 平台输出每秒积分 |
|---|---|---|
| 480P | 0.371 | 0.371 |
| 1080P | 1.390 | 1.390 |

平台公式：

```text
总积分 = duration × 输出每秒积分
```

上游价格恰好是 3 位小数，无需舍入；失败或取消时全额退回。

## 9 配置

| 配置项 | 值 |
|---|---|
| 供应商名称 | `apimart` |
| 供应商模型 ID | `kling-v4.5-preview` |
| 平台模型名 | 自行配置（示例 `Kling-V4.5-Preview`） |
| 模型类型 | `video` |
| 端点 | `/v1/videos/generations` |
| 参数规格 | 见下文 |
| 计费规则 | `480P`、`1080P` 两个档位 |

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
      "max_length": 20000,
      "count_mode": "codepoint"
    },
    {
      "key": "resolution",
      "widget": "segmented",
      "label": "分辨率",
      "group": "basic",
      "required": true,
      "options": ["480P", "1080P"]
    },
    {
      "key": "duration",
      "widget": "number",
      "label": "时长（秒）",
      "group": "basic",
      "required": true,
      "min": 3,
      "max": 45,
      "step": 1,
      "integer": true
    },
    {
      "key": "ratio",
      "widget": "segmented",
      "label": "画面比例",
      "hint": "仅文生视频生效；上传图片后画幅跟随首帧",
      "group": "basic",
      "required": true,
      "options": ["21:9", "16:9", "4:3", "1:1", "3:4", "9:16"]
    },
    {
      "key": "images",
      "path": "image_ids",
      "widget": "ref_images",
      "label": "首帧 / 尾帧图片",
      "hint": "按顺序上传：第 1 张为首帧，第 2 张为尾帧（可选）",
      "group": "reference",
      "max_count": 2,
      "allowed_mime_types": ["image/jpeg", "image/png", "image/webp", "image/heic", "image/heif"],
      "max_file_bytes": 31457280
    }
  ]
}
```

说明：

- 不开放 `adaptive`：上游比例枚举中没有该值，且平台暂无按条件生效的参数校验；
  图生视频时 `ratio` 仍必填但不发送给上游；
- 首尾帧复用 `ref_images` 控件，按上传顺序生效；独立的首帧/尾帧上传控件不在本期范围；
- 分辨率集合必须与计费价目表一致（管理端保存时交叉校验）。

## 10 代码与测试

| 内容 | 位置 |
|---|---|
| 供应商实现 | `supplier/apimart.go`（`apimartVideoModels`、`buildAPIMartVideoRequest`、`VideoGenerate`、`TaskQuery`） |
| 供应商单元测试 | `supplier/apimart_test.go`（Kling 用例） |
| 控制器与参考文件解析 | `controller/video.go` |
| 计费计算 | `controller/video_billing.go` |
| 参数规格解析与校验 | `videoparam/` |
| 任务状态与对账 | `model/task.go`、`controller/image.go` |
