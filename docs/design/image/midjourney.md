# Midjourney 接入设计（midjourney）

## 1 范围

本文说明平台模型 `midjourney` 的内部实现。通用图像链路见 [README.md](README.md)，调用方文档见 [midjourney.md](../../api/image/midjourney.md)。

## 2 供应商与端点

复用现有 APIMart 供应商，仅图像生成路径与请求体不同；任务查询与普通图像任务共用 `/v1/tasks/{id}`，响应结构与普通 APIMart 图像任务一致。

| 项目 | 值 |
|---|---|
| 供应商名称 | `apimart` |
| 上游提交路径 | `/v1/midjourney/generations` |
| 上游查询路径 | `/v1/tasks/{id}?language=zh` |
| 供应商模型 ID | `midjourney`（`supplier.apimartMidjourneyModels` 的登记 key） |

## 3 路由

`apimart.ValidateImageRequest` 与 `apimart.ImageGenerate` 按 `VendorModelID` 是否命中 `apimartMidjourneyModels` 分流：

- 命中：走 MJ 校验、`/v1/midjourney/generations` 与 MJ 请求体构造；
- 未命中：保持原有普通图像模型逻辑。

供应商模型 ID 未登记为 `midjourney` 时按普通 APIMart 模型处理（会因平台模型未登记规格而 fail-closed 拒绝）。

## 4 请求体

发给上游的字段：

| 字段 | 值 |
|---|---|
| `prompt` | 调用方提示词 |
| `version` | 平台 `version` 字段（9 个版本之一，原样透传，包括 `niji x`） |
| `speed` | 平台 `speed` 字段（`relax` / `fast`） |
| `nsfw_check` | 固定 `false` |
| `image_urls` | 有垫图时写入 |

不写 `model`、`size`、`resolution`、`n`。平台不开放 `size` 字段：比例由用户在 prompt 的 `--ar` 中指定。

## 5 参数校验

在扣费前执行：

- `prompt` 非空；
- `version` 必须在 9 个版本内（大小写不敏感，归一化为小写）；
- `speed` 必须是 `relax` / `fast`；
- prompt 不得包含平台管控的原生参数 `--v` / `--version` / `--niji` / `--fast` / `--relax` / `--turbo` / `--repeat`；
- 参考图上限 5 张（`image_ids` 非空时只数 `image_ids`）。

## 6 参数规格（param_spec）

种子文件 `imageparam/seeds/midjourney.json`，映射平台模型名 `midjourney`：

- `prompt`：textarea，必填，最多 4000 字符；
- `version`：segmented，默认 `8.2`，9 个版本选项；
- `speed`：segmented，默认 `relax`，选项 `relax` / `fast`；
- `images`（path=`image_ids`）：ref_images，最多 5 张，单张 10MB。

规格不声明 `size` / `resolution`：控制器 `clearUnsupportedImageParams` 会清空调用方传入的对应字段，避免进入上游请求。客户端无需改动，`version` / `speed` 会作为高级参数的分段控件渲染。

## 7 计费

- `ImageGenerateRequest` 增加 `Version` / `Speed` 标准字段；
- 计费条件字段扩展 `speed`（`CreditParamNames` / `CreditParams` 与管理端 `CREDIT_PARAM_NAMES` 同步）；
- `version` 不参与计费；
- 管理端为模型配置参数组合规则：`speed=relax` 与 `speed=fast`。`speed` 默认值由参数规格在计费前补齐，保证命中规则。

## 8 任务查询与多结果

APIMart 的 Midjourney 任务查询返回 `data.result.images[0].url` 为 4 个地址的数组，与普通 APIMart 图像任务结构一致：

- `apimart.TaskQuery` 将全部地址写入 `Data.url`（第 1 张）与 `Data.urls`（完整数组）；
- 控制器 `persistCompletedAssets` 按顺序逐张转存：单结果沿用原路径，多结果逐张转存并保留空槽位；
- `tasks` 新增 `result_file_ids`（JSON 数组），`file_id` 仍写第 1 个非空 ID；
- `GetTask` 对多结果返回顶层 `file_ids` 与 `data.urls` / `data.urls_vendor`，单结果响应保持不变；
- 某张转存失败时，该槽位在查询响应中回落到对应上游原始地址（上游地址约 3 天有效）；
- 截止时间、轮询节奏与其他图片模型一致（不单独放宽 relax）。

## 9 客户端

`futureai-image` 支持多结果展示与下载：

- `TaskSnapshot.imageUrls` 读取 `data.urls`，`imageUrl` 保留为第 1 张；
- 完成页 2×2 网格展示，支持单张/全部下载；
- 历史记录保存 `imageUrls` / `sourceUrls`（旧记录回退 `imageUrl`），历史页 2×2 缩略图展示；
- 主进程新增 `download-and-save-images` 批量下载 IPC，文件名带序号避免覆盖。

## 10 代码与测试

| 内容 | 位置 |
|---|---|
| Supplier Midjourney 规格与请求构造 | `supplier/apimart.go` |
| 计费标准字段 | `supplier/supplier.go`、`controller/image.go` |
| 参数规格引擎与种子 | `imageparam/spec.go`、`imageparam/seeds/midjourney.json` |
| 多结果转存与响应 | `controller/image.go`、`model/task.go` |
| 客户端多图 | `futureai-image/src/services/pollManager.ts`、`pages/ImageGeneration.tsx`、`pages/ImageHistory.tsx`、`main.ts` |
