# 语音合成链路设计

## 1. 范围

本文说明 `/v1/audio/tts` 的接口、任务、计费与 DeepSeek 接入。语音合成采用与图像、视频一致的异步任务模型：提交返回 `taskId`，完成后通过任务查询接口获取结果。

本期只接入 DeepSeek 内置音色。自定义音色、音色设计、音色克隆与实时流式合成不在本期范围，接口结构为这些能力保留扩展位。

## 2. 与现有链路的关系

复用以下模块：

- 端点、模型、供应商与供应商模型映射；
- `tasks` 任务表、对账循环与任务查询接口；
- 积分预扣、失败退款与积分日志；
- 对象存储结果转存与公开文件读取。

新增以下模块：

- `type=audio` 的模型参数规格解析；
- 音频计费规则；
- DeepSeek TTS 供应商适配器。

任务类型使用 `audio`。现有轮询节奏已包含音频档位（`controller/image.go` 的 `taskPollInterval`），不需要新增节奏。

## 3. 公开接口

### 3.1 端点

```http
POST /v1/audio/tts
```

请求需要 API Key。认证、限流与请求体上限沿用 `/v1/*` 的通用规则。

### 3.2 请求字段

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

### 3.3 voice 结构

`voice` 是带类型判别的对象。当前支持 `builtin`，为自定义音色保留 `custom`。

| 字段 | 类型 | 说明 |
|---|---|---|
| `type` | string | `builtin` 或 `custom` |
| `id` | string | `builtin` 为模型规格中的内置音色 ID；`custom` 为平台自定义音色 ID |

两种写法：

```json
{ "type": "builtin", "id": "stella" }
```

```json
{ "type": "custom", "id": "cv_..." }
```

本期 DeepSeek 模型只声明 `builtin`，提交 `custom` 返回 400。

自定义音色必须先通过独立接口上传并创建，TTS 请求不接受音频文件或文件 ID。创建流程与文件存储策略不在本期范围，`type=custom` 仅作为接口预留。

校验规则：

- `voice` 省略时使用 `param_spec` 的默认值；
- `type` 不在模型声明的 `voice_types` 中返回 400；
- `builtin` 的 `id` 必须在 `options` 中；
- `custom` 的 `id` 必须属于当前用户且状态可用，本期不实现。

### 3.4 固定行为

以下行为不出现在公开请求中。

| 行为 | 取值 |
|---|---|
| 音频格式 | 固定 `wav` |
| Markdown 过滤 | 固定开启 |

DeepSeek 适配器固定向上游发送 `format=wav` 与 `filter_markdown=true`。结果文件扩展名为 `.wav`。

后续若需要开放其他格式，再在请求中增加可选字段，默认值保持 `wav`。

### 3.5 响应

提交成功返回 `taskId`：

```json
{
  "code": "success",
  "taskId": "task_e629c5e8a37a614cf2289f650585aae4"
}
```

参数错误沿用现有生成接口的结构：

```json
{
  "code": "fail",
  "error_code": "PARAM_UNSUPPORTED_VALUE",
  "param": "voice",
  "message": "voice.id 不在模型支持的内置音色中"
}
```

任务完成后，`GET /v1/tasks/:task_id` 返回：

```json
{
  "taskId": "task_e629c5e8a37a614cf2289f650585aae4",
  "status": "completed",
  "kind": "audio",
  "file_id": "file_6d41e4bf9a4bfac7b1ff97d7.wav",
  "data": {
    "url": "https://futureaiapi.com/v1/images/get/file_6d41e4bf9a4bfac7b1ff97d7.wav",
    "url_expires_at": "2026-11-08T12:00:00Z",
    "content_type": "audio/wav",
    "duration_ms": 12345,
    "size_bytes": 592560
  },
  "error": null
}
```

任务失败时 `status=failed`，`error.code` 与现有任务一致，积分已退回。

## 4. 模型与参数规格

### 4.1 模型类型

语音合成模型使用 `type=audio`。参数规格由新增的 `audioparam` 包解析，与 `imageparam`、`videoparam` 并列。

管理端保存规格时必须显式分发 `audio`，不能落入图像解析的默认分支。

### 4.2 参数规格

DeepSeek TTS 的规格如下：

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

`voice` 是新增控件。`options` 只描述内置音色；自定义音色 ID 不进入 `options`，由未来的自定义音色接口提供。

`count_mode` 使用 `cjk_weighted`：汉字计 2 个字符，其他字符计 1 个。DeepSeek 的计费口径与此一致。不能使用 `gbk_bytes`，因为标点、假名等字符的字节数可能与 DeepSeek 的口径不同。

### 4.3 模型列表

`GET /v1/models` 需要为 `type=audio` 的模型下发 `param_spec`。由于新增 `voice` 控件与 `voice_types` 字段，建议将 `param_spec_version` 提升到 2。

### 4.4 管理端配置

- 新建端点 `/v1/audio/tts`；
- 新建 `type=audio` 的模型并绑定该端点；
- 为模型配置供应商与供应商模型；
- 保存音频参数规格；
- 配置音频计费规则；
- 内置音色直接写在参数规格的 `options` 中，不需要单独的音色表或查询接口。

## 5. 供应商适配

### 5.1 接口

新增音频供应商接口，与图像、视频供应商并列：

```go
type AudioSupplier interface {
    TTS(ctx context.Context, req TTSRequest) TTSResponse
}
```

`TTSRequest` 使用平台标准字段：`Input`、`VendorVoiceID`、`Format`、`FilterMarkdown` 与 `VendorModelID`。

`TTSResponse` 包含：

- `Code`：`success` 或 `fail`；
- `Audio`：流式读取器；
- `ContentType`：上游返回的音频类型；
- `FailureKind`：区分明确拒绝与结果不确定；
- `Usage`：可选的音频时长等元数据。

DeepSeek 是同步流式接口，没有任务查询能力。适配器返回音频流，由平台读取完整后落库。

### 5.2 DeepSeek 映射

| 平台 | DeepSeek |
|---|---|
| 接口 | `POST https://api.deepseek.com/v1/tools/tts` |
| 认证 | `Authorization: Bearer <API Key>` |
| 文本 | `text` |
| 音色 | `voice_id` |
| 格式 | 固定 `wav` |
| Markdown | 固定 `true` |

DeepSeek 内置音色如下。

| 平台 `voice.id` | 名称 | 说明 |
|---|---|---|
| `stella` | 海星 | 女声，默认 |
| `tide` | 暗潮 | 男声 |

DeepSeek 的限制：

- 单次最多 10000 个计费字符；
- 请求体最大 64 KiB；
- 单次最多返回 30 分钟音频；
- 每个账号最多 50 个并发请求；
- 不支持调节语速；
- 不支持中断后续传。

### 5.3 错误映射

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

### 5.4 流式读取与超时

DeepSeek 的成功响应是音频流，适配器不能把整个响应读入内存后再返回。平台使用流式读取器，边读边写入结果存储。

出站调用的限制如下。

| 项 | 取值 |
|---|---|
| 等待响应头超时 | 60 秒 |
| 读取空闲超时 | 60 秒 |
| 整体处理超时 | 40 分钟 |
| 最大音频字节数 | 按模型配置，超过后任务失败并退款 |

通用出站客户端的 8MB 响应体上限不适用于音频流，需要专用的流式读取路径。

### 5.5 并发控制

DeepSeek 每个账号最多 50 个并发请求。平台所有用户共用同一供应商账号，需要按供应商维度限制并发。

任务排队等待并发位。超过整体截止时间仍未开始上游调用的任务失败并退款。

## 6. 任务流程

### 6.1 提交流程

1. 解析请求体，按模型参数规格校验 `text` 与 `voice`；
2. 查找端点、模型与可用供应商；
3. 将 `voice` 归一化为 `VoiceRef{Type, ID}`，并解析为供应商音色 ID；
4. 按 `count_mode` 计算计费字符与积分；
5. 处理 `Idempotency-Key`；
6. 创建任务并扣费，`kind=audio`，`status=processing`；
7. 返回 `taskId`。

任何参数错误、余额不足或无可用供应商，都在创建任务之前返回，不扣费。

### 6.2 后台处理

任务创建后由后台 goroutine 调用 DeepSeek：

1. 使用独立 context 发起上游请求；
2. 读取完整音频流，同时写入结果存储；
3. 探测音频时长；
4. 写入 `file_id` 与结果元数据；
5. 任务置为 `completed`。

DeepSeek 没有任务查询接口，因此后台 goroutine 必须完成调用、读取、转存与完成整个过程。进程在读取过程中重启时，任务停留在 `processing`，由截止时间兜底转为 `failed` 并退款；上游可能已经产生成本，这是同步上游接入的已知代价。

### 6.3 截止时间

| 阶段 | 时限 |
|---|---|
| 上游提交确认 | 60 秒 |
| 整体完成 | 40 分钟 |

任务进入终态后不再轮询。音频任务沿用现有轮询节奏：0–1 分钟每 2 秒，1–5 分钟每 5 秒，5 分钟以后每 15 秒。

### 6.4 幂等

提交时支持 `Idempotency-Key`。同一用户使用相同键重复提交只创建一次任务，返回首次的 `taskId`。规则与图像、视频生成一致。

## 7. 计费

### 7.1 计费口径

```text
计费字符 = count(text, cjk_weighted)
积分 = max(最低积分, ceil(计费字符 / 1000 × 每千字符积分))
```

汉字计 2，其他字符计 1。服务端校验、计费与任务响应使用同一口径。

### 7.2 计费规则

新增 `audio_credit_rules`，每个模型一条。

| 字段 | 说明 |
|---|---|
| `model_id` | 模型 |
| `billing_mode` | `per_character` |
| `credits_per_1k_chars` | 每千计费字符积分 |
| `min_credits` | 单次最低积分 |
| `free_chars` | 每次免费字符数，可选 |
| `status` | 启用状态 |

最低积分用于避免短文本的金额在积分精度收敛后变成 0。现有扣费逻辑拒绝“正数却收敛为 0”的金额。

### 7.3 扣费与退款

- 提交时预扣，任务记录 `preauth_credits` 与 `settled_credits` 相同；
- 输入文本确定，不需要完成后二次结算；
- 任务失败或超时全额退款；
- 退款使用任务维度的幂等标记，避免重复退款。

### 7.4 公开定价

`GET /api/pricing` 增加音频计费规则，返回 `billing_mode`、`count_mode`、`credits_per_1k_chars`、`min_credits` 与 `free_chars`，供客户端预估。

## 8. 结果

任务完成后返回 `file_id`、`data.url`、`url_expires_at`、`content_type`、`duration_ms` 与 `size_bytes`。

音频结果沿用现有结果转存机制，文件扩展名为 `.wav`。自定义音色文件是否使用对象存储不在本期讨论。

## 9. 扩展性

### 9.1 自定义音色

`voice.type=custom` 已预留。自定义音色通过独立接口先上传并创建，TTS 只接收 `cv_...` 音色 ID。

本期不实现自定义音色的上传、创建、供应商克隆与存储。TTS 接口不需要为这些流程增加字段。

### 9.2 更多供应商

新增供应商时实现 `AudioSupplier`，在工厂函数注册，并在管理端配置供应商模型。平台标准字段不变。

供应商若返回异步任务 ID，可复用现有 `TaskQuerier` 与对账循环。DeepSeek 不需要。

### 9.3 实时流式合成

实时流式合成与异步任务语义不同，后续使用独立端点，例如 `/v1/audio/tts/stream`。不复用本接口的 `taskId` 响应。

## 10. 待定事项

| 事项 | 说明 |
|---|---|
| 自定义音色上传与创建 | 接口、任务类型、供应商克隆、文件存储策略 |
| 音频结果存储 | 30 分钟 WAV 的体积、流式上传与清理策略 |
| 音频结果读取路径 | 是否新增 `/v1/files/get/:file_id` |
| 多供应商内置音色枚举 | 一个模型绑定多个供应商时，`voice.options` 如何保持一致 |
| 多实例并发控制 | 内存信号量只能限制单实例 |

## 11. 代码位置

| 内容 | 计划位置 |
|---|---|
| 音频请求与任务流程 | `controller/audio.go` |
| 音频参数规格解析 | `audioparam/spec.go`、`audioparam/validate.go` |
| 供应商接口与工厂 | `supplier/audio.go` |
| DeepSeek 适配器 | `supplier/deepseek.go` |
| 音频计费规则 | `model/audio_credit_rule.go` |
| 管理端规格分发 | `controller/admin_model.go` |
| 模型列表下发规格 | `controller/model.go` |
| 路由注册 | `router/router.go` |
| 客户端接入文档 | `docs/api/audio/`，本期暂不编写 |
