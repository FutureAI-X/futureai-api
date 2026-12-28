# Midjourney（midjourney）

`POST /v1/images/generations`，平台模型名 `midjourney`，上游为 APIMart 的 Midjourney 接口。

## 1 参数

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `prompt` | string | 是 | 提示词，尺寸比例写在 `--ar` 中（如 `--ar 16:9`）；可使用 `--s`、`--seed`、`--no`、`--cref` 等原生参数 |
| `version` | string | 否 | 版本，默认 `8.2`；可选 `5.1`、`5.2`、`6.1`、`7`、`8.1`、`8.2`、`niji 6`、`niji 7`、`niji 8` |
| `speed` | string | 否 | 速度，默认 `relax`；可选 `relax`、`fast` |
| `image_ids` | string[] | 否 | 垫图（最多 5 张），走平台上传接口返回的 file_id |
| `image_urls` | string[] | 否 | 垫图 URL 数组（最多 5 张）；`image_ids` 非空时忽略 |

本模型不使用 `size`、`resolution`、`quality`、`output_format`、`complexity` 字段，传入会被忽略。

### 1.1 prompt 参数限制

以下 MJ 原生参数由平台字段控制，写在 prompt 中会在扣费前返回 400：

- `--v` / `--version`、`--niji`：请使用 `version` 字段；
- `--fast` / `--relax` / `--turbo`：请使用 `speed` 字段；
- `--repeat`：平台不开放重复生成。

其余原生参数（`--ar`、`--s`/`--stylize`、`--c`、`--w`、`--seed`、`--no`、`--tile`、`--iw`、`--sref`、`--cref`、`--dref`、`--raw`、`--style`、`--quality` 等）放行，由上游校验版本支持情况；不支持的组合会导致任务失败并退款。

## 2 请求示例

```json
{
  "model": "midjourney",
  "prompt": "a beautiful sunset over mountains --ar 16:9",
  "version": "8.2",
  "speed": "fast"
}
```

垫图示例：

```json
{
  "model": "midjourney",
  "prompt": "turn this product into a luxury studio photo",
  "version": "8.2",
  "image_ids": ["file_1a2b3c4d5e6f"]
}
```

## 3 结果

一次 Imagine 生成 4 张图片，任务完成后返回 `file_ids` 与 `data.urls`（4 个地址），`data.url` 为第 1 张。字段说明见 [图像生成](../image/README.md#6-响应) 与 [查询任务](../tasks/get-task.md#3-结果字段)。

只读取 `data.url` 的旧客户端会拿到第 1 张图；完整展示 4 张请读取 `data.urls`。

## 4 计费

只按 `speed` 区分价格：管理端为 `midjourney` 模型配置两条参数组合规则，条件分别为 `speed=relax` 与 `speed=fast`。版本、尺寸、参考图不影响单价。

## 5 管理端配置

| 配置项 | 值 |
|---|---|
| 供应商 | `apimart` |
| 供应商模型 ID | `midjourney` |
| 平台模型名 | `midjourney` |
| 模型类型 | `image` |
| 端点 | `/v1/images/generations` |
| 参数规格 | `imageparam` 的 Midjourney 种子规格（`version` / `speed` 为 segmented，参考图上限 5） |
| 计费 | 参数组合 `speed=relax`、`speed=fast` 各一条 |
