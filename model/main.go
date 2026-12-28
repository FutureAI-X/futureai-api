package model

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/FutureAI-X/futureai-api/common"
	"github.com/FutureAI-X/futureai-api/imageparam"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// DB 全局数据库实例
var DB *gorm.DB

// newGormConfig 创建 GORM 配置
func newGormConfig() *gorm.Config {
	return &gorm.Config{
		DisableForeignKeyConstraintWhenMigrating: true,
		Logger:                                   logger.Default.LogMode(logger.Silent),
	}
}

// openPostgreSQL 打开 PostgreSQL 连接
func openPostgreSQL(dsn string) (*gorm.DB, error) {
	common.SysLog("using PostgreSQL as database")
	return gorm.Open(postgres.New(postgres.Config{
		DSN:                  dsn,
		PreferSimpleProtocol: true,
	}), newGormConfig())
}

// InitDB 初始化数据库
// 后续扩展 MySQL: 在此函数中根据 SQL_DSN 前缀选择驱动
func InitDB() error {
	dsn := os.Getenv("SQL_DSN")
	if dsn == "" {
		return fmt.Errorf("SQL_DSN environment variable is required")
	}

	db, err := openPostgreSQL(dsn)
	if err != nil {
		return fmt.Errorf("failed to connect to database: %w", err)
	}

	if common.DebugEnabled {
		db = db.Debug()
	}

	DB = db

	// 配置连接池
	sqlDB, err := DB.DB()
	if err != nil {
		return err
	}
	// 连接池参数。
	//
	// SQL_MAX_LIFETIME 默认 1800 秒而不是 60：连接存活超时后归还即被关闭，
	// 设成 60 秒意味着稳定流量下每分钟把整个连接池重建一遍。PostgreSQL 的
	// 每个连接是一个独立后端进程（fork + 认证往返 + 可观的常驻内存），
	// 高频重建会持续给数据库制造无谓开销。
	//
	// 同时补 SetConnMaxIdleTime：只限寿命不限空闲的话，低峰期攒下的空闲连接
	// 会一直占着数据库侧的后端进程，直到寿命到期。
	sqlDB.SetMaxIdleConns(common.GetEnvOrDefault("SQL_MAX_IDLE_CONNS", 10))
	sqlDB.SetMaxOpenConns(common.GetEnvOrDefault("SQL_MAX_OPEN_CONNS", 80))
	sqlDB.SetConnMaxLifetime(time.Second * time.Duration(common.GetEnvOrDefault("SQL_MAX_LIFETIME", 1800)))
	sqlDB.SetConnMaxIdleTime(time.Second * time.Duration(common.GetEnvOrDefault("SQL_MAX_IDLE_TIME", 600)))

	// 数据库迁移（migrateDB 内部已包含 addTableComments，此处不再重复调用：
	// 每次启动多跑近百条 COMMENT ON DDL 纯属浪费，还要取对象锁）
	common.SysLog("database migration started")
	err = migrateDB()
	if err != nil {
		return fmt.Errorf("failed to migrate database: %w", err)
	}

	// 为存量图像模型写入默认参数规格。只在 param_spec 为空时写入，
	// 不覆盖管理端已经保存的配置。
	if err := seedImageParamSpecs(); err != nil {
		common.SysError("failed to seed image param specs: " + err.Error())
	}

	// 创建默认 root 用户（如果不存在）
	err = CreateRootUserIfNeed()
	if err != nil {
		common.SysError("failed to create root user: " + err.Error())
	}

	// 计费采用 fail-closed：缺少规则的模型会拒绝服务而非静默免费。
	// 启动时列出这些模型，便于上线前补齐。
	warnModelsWithoutCreditRule()

	// 模型类型参与参考图加价判定，值不合法会让扣费静默偏离预期
	warnInvalidModelTypes()

	return nil
}

// seedImageParamSpecs 为存量图像模型写入默认参数规格。
//
// 只更新 param_spec 为 NULL、空串或 JSON null 的行；管理端已经保存的配置不会被覆盖。
// 写入前先执行元校验，避免坏种子进入数据库。
func seedImageParamSpecs() error {
	seeds := imageparam.SeedSpecs()
	for name, spec := range seeds {
		if strings.TrimSpace(spec) == "" {
			common.SysErrorf("[模型] 参数规格种子为空: %s", name)
			continue
		}
		if _, err := imageparam.ParseSpec(spec); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		res := DB.Model(&Model{}).
			Where("name = ? AND (type = ? OR type = '')", name, ModelTypeImage).
			Where("param_spec IS NULL OR btrim(param_spec::text) IN ('', 'null')").
			Update("param_spec", gorm.Expr("?::jsonb", spec))
		if res.Error != nil {
			return fmt.Errorf("%s: %w", name, res.Error)
		}
		if res.RowsAffected > 0 {
			common.SysLogf("[模型] 已写入参数规格: %s", name)
		}
	}
	return nil
}

// warnInvalidModelTypes 启动时列出类型为空或不在枚举内的模型。
//
// 类型不只是展示字段——参考图附加计费要看它是不是「图像生成」，所以一个非法值
// 会直接改变扣费金额。列出来让运维能提前发现（例如有人直接用 SQL 改过）。
func warnInvalidModelTypes() {
	var models []Model
	if err := DB.Find(&models).Error; err != nil {
		common.SysError("failed to check model types: " + err.Error())
		return
	}

	var invalid []string
	for _, m := range models {
		if !IsValidModelType(m.Type) {
			invalid = append(invalid, fmt.Sprintf("%s(type=%q)", m.Name, m.Type))
		}
	}

	if len(invalid) == 0 {
		return
	}

	common.SysErrorf("[模型] 以下 %d 个模型的类型为空或不在枚举内，参考图计费判定可能异常: %s",
		len(invalid), strings.Join(invalid, ", "))
	common.SysErrorf("[模型] 合法类型: %s；请在管理后台重新选择模型类型", strings.Join(modelTypeKeys(), ", "))
}

// modelTypeKeys 把合法类型拼成可读列表，供告警文案使用
func modelTypeKeys() []string {
	keys := make([]string, len(AllModelTypes))
	for i, t := range AllModelTypes {
		keys[i] = string(t)
	}
	return keys
}

// warnModelsWithoutCreditRule 启动时列出缺少启用计费规则的启用模型。
// 计费是 fail-closed 的：未配置规则的模型会返回「暂不可用」，
// 因此这里必须提前把清单打出来，避免上线后才发现模型不可用。
//
// 图像模型看 credit_rules，视频模型看 video_credit_rules；两者互斥。
// 视频规则还要求至少配置一个分辨率档位，否则任何请求都会在匹配费率时失败。
func warnModelsWithoutCreditRule() {
	var models []Model
	if err := DB.Where("status = ?", 1).Find(&models).Error; err != nil {
		common.SysError("failed to check credit rules: " + err.Error())
		return
	}

	missing := []string{}
	checked := 0
	for _, m := range models {
		checked++

		if m.Type == ModelTypeVideo {
			var count int64
			if err := DB.Model(&VideoCreditRate{}).
				Joins("JOIN video_credit_rules ON video_credit_rules.id = video_credit_rates.rule_id").
				Where("video_credit_rules.model_id = ? AND video_credit_rules.status = ?", m.ID, 1).
				Count(&count).Error; err != nil {
				continue
			}
			if count == 0 {
				missing = append(missing, m.Name+"(视频)")
			}
			continue
		}

		if m.Type == ModelTypeTTS {
			var count int64
			if err := DB.Model(&AudioCreditRule{}).
				Where("model_id = ? AND status = ?", m.ID, 1).
				Count(&count).Error; err != nil {
				continue
			}
			if count == 0 {
				missing = append(missing, m.Name+"(TTS)")
			}
			continue
		}

		// ASR 尚未实现端点与计费，暂不参与缺失规则告警。
		if m.Type == ModelTypeASR {
			continue
		}

		var count int64
		if err := DB.Model(&CreditRule{}).
			Where("model_id = ? AND status = ?", m.ID, 1).
			Count(&count).Error; err != nil {
			continue
		}
		if count == 0 {
			missing = append(missing, m.Name)
		}
	}

	if len(missing) == 0 {
		common.SysLogf("[计费] 全部 %d 个启用模型均已配置计费规则", checked)
		return
	}

	common.SysErrorf("[计费] 以下 %d 个启用模型缺少计费规则，调用将被拒绝: %s",
		len(missing), strings.Join(missing, ", "))
	common.SysErrorf("[计费] 请在管理后台为上述模型配置计费规则；如需免费，请显式配置一条 0 积分的规则（视频模型至少需要一个分辨率档位）")
}

// uniqueIndexPrechecks 需要在建立唯一索引前排查重复数据的表
// （table / columns 均为编译期常量，不来自外部输入）
var uniqueIndexPrechecks = []struct {
	table   string
	columns string
	label   string
}{
	{"vendors", "name", "供应商名称"},
	{"endpoints", "path", "端点路径"},
	{"vendor_models", "vendor_id, model_id", "供应商-模型关联"},
	{"model_endpoints", "model_id, endpoint_id", "模型-端点关联"},
	{"credit_rules", "model_id", "模型积分规则"},
	{"video_credit_rules", "model_id", "模型视频积分规则"},
	{"video_credit_rates", "rule_id, resolution", "视频计费分辨率档位"},
	{"files", "file_id", "文件ID"},
}

// precheckUniqueIndexes 在建立唯一索引前检测重复数据。
// 若存在重复行，GORM 只会抛出底层唯一索引冲突错误，很难定位；
// 这里提前列出具体重复值，让运维可以按提示清理后再启动。
func precheckUniqueIndexes() error {
	var problems []string

	for _, c := range uniqueIndexPrechecks {
		query := fmt.Sprintf(
			"SELECT %s, COUNT(*) AS duplicate_count FROM %s GROUP BY %s HAVING COUNT(*) > 1 LIMIT 20",
			c.columns, c.table, c.columns,
		)

		var rows []map[string]interface{}
		if err := DB.Raw(query).Scan(&rows).Error; err != nil {
			// 表尚不存在（首次部署）时忽略
			continue
		}
		for _, row := range rows {
			problems = append(problems, fmt.Sprintf("  %s(%s): %v", c.label, c.columns, row))
		}
	}

	if len(problems) > 0 {
		return fmt.Errorf(
			"检测到重复数据，无法建立唯一索引。请先清理以下记录后重新启动：\n%s",
			strings.Join(problems, "\n"),
		)
	}
	return nil
}

// migrateDB 数据库迁移
func migrateDB() error {
	// 清理 tasks 表中 user_id 为 NULL 的记录（AutoMigrate 加 NOT NULL 约束前需要先处理）。
	//
	// 表不存在时直接跳过：全新部署上 tasks 由下面的 AutoMigrate 创建，此处先跑 UPDATE
	// 只会得到 "relation \"tasks\" does not exist"。那是首次启动的正常路径，不是故障 ——
	// 照原样打出来会被读成启动失败，所以这种情况下不打任何日志。
	if DB.Migrator().HasTable("tasks") {
		// 同理，无事可做时也不打日志：每次启动都打一行「已清理」同样是噪音，
		// 只在真的改动了行数时才报出来。
		if res := DB.Exec("UPDATE tasks SET user_id = 0 WHERE user_id IS NULL"); res.Error != nil {
			common.SysError("pre-migrate cleanup (tasks.user_id nulls): " + res.Error.Error())
		} else if res.RowsAffected > 0 {
			common.SysLogf("pre-migrate cleanup: 已将 %d 行 tasks.user_id 由 NULL 置为 0", res.RowsAffected)
		}
	}

	// 唯一索引前置检查：给出可操作的错误信息，而非底层数据库报错
	if err := precheckUniqueIndexes(); err != nil {
		return err
	}

	// 修正 per_token 单价列的历史命名。必须在 AutoMigrate 之前：
	// 否则模型声明的新列会先被建出来，旧列里的数据就留在旧名字下。
	if err := migratePerMTokColumnNames(); err != nil {
		return err
	}

	err := DB.AutoMigrate(
		&User{},
		&Token{},
		&Vendor{},
		&Model{},
		&VendorModel{},
		&Endpoint{},
		&ModelEndpoint{},
		&Task{},
		&CreditRule{},
		&CreditRuleItem{},
		&CreditRuleCondition{},
		&VideoCreditRule{},
		&VideoCreditRate{},
		&AudioCreditRule{},
		&CreditLog{},
		&File{},
		&App{},
		&AppRelease{},
	)
	if err != nil {
		return err
	}

	// 修正历史库上建错的索引：必须放在 AutoMigrate 之后
	if err := ensureUniqueCreditRuleIndex(); err != nil {
		return err
	}

	// 积分列需要从建表时的标度放宽到 CreditStorageScale，同样放在 AutoMigrate 之后
	if err := ensureCreditColumnScale(); err != nil {
		return err
	}

	// API Key 明文列哈希化并删除。必须在 AutoMigrate 之后（新列由它建出来），
	// 也必须在开始服务之前完成（旧列是 NOT NULL，留着它新插入会失败）。
	if err := migrateAPIKeyPlaintext(); err != nil {
		return err
	}

	// 任务状态收敛为 processing / completed / failed，并回填截止时间与失败原因。
	if err := migrateTaskStatusModel(); err != nil {
		return err
	}

	// 回填任务类型（历史视频任务）与调度时间。
	if err := migrateTaskKindAndPolling(); err != nil {
		return err
	}

	// 旧 pixel_size 规格里的 preset label 不再支持，清理后再进入严格解析。
	if err := migrateParamSpecPresetLabels(); err != nil {
		return err
	}

	// 添加表和字段注释
	return addTableComments()
}

// migrateAPIKeyPlaintext 把 api_keys.key 里的明文迁移成哈希，然后删除该列。
//
// 背景：API Key 原先以明文存进 api_keys.key，谁拿到库或备份就直接拿到可用的
// 用户凭证——而按 deploy/backup.sh 的做法，备份里同时还带着 .env（能解开供应商
// 密钥），等于一次泄露带走全部凭证。改为只存 SHA-256 之后，拖库拿不到凭证；
// 代价是完整 key 只在创建时显示这一次。
//
// 三步：回填 → 校验无遗漏 → 删列。任何一步失败都返回错误让服务拒绝启动：
// 停在半迁移状态只会产生更难查的故障。回填是幂等的（同一明文哈希相同），
// 处理完问题重启即可重跑。
func migrateAPIKeyPlaintext() error {
	// 全新库没有这一列（模型里已无此字段），已迁移过的库也没有。
	// 但已迁移过的库仍可能需要补展示长度（见 backfillAPIKeyLength）。
	if !columnExists("api_keys", "key") {
		return backfillAPIKeyLength()
	}

	common.SysLog("[迁移] 检测到 api_keys.key 明文列，开始哈希化")

	type legacyRow struct {
		ID  int
		Key string
	}
	var rows []legacyRow
	if err := DB.Raw("SELECT id, key FROM api_keys").Scan(&rows).Error; err != nil {
		return fmt.Errorf("读取 api_keys 明文失败: %w", err)
	}

	for _, row := range rows {
		key := strings.TrimSpace(row.Key)
		if key == "" {
			return fmt.Errorf("api_keys.id=%d 的 key 为空，无法哈希化；请人工确认该行后再启动", row.ID)
		}
		prefix, suffix := APIKeyDisplayParts(key)
		if err := DB.Exec(
			"UPDATE api_keys SET key_hash = ?, key_prefix = ?, key_suffix = ?, key_length = ? WHERE id = ?",
			HashAPIKey(key), prefix, suffix, len(key), row.ID,
		).Error; err != nil {
			return fmt.Errorf("哈希化 api_keys.id=%d 失败: %w", row.ID, err)
		}
	}

	// 删列之前必须确认没有漏网的行：删了就再也拿不回明文。
	var remaining int64
	if err := DB.Raw(
		"SELECT COUNT(*) FROM api_keys WHERE key_hash IS NULL OR key_hash = '' OR key_length IS NULL OR key_length = 0",
	).Scan(&remaining).Error; err != nil {
		return fmt.Errorf("校验哈希化结果失败: %w", err)
	}
	if remaining > 0 {
		return fmt.Errorf("仍有 %d 行未完成哈希化，已中止且**未删除**明文列，请处理后重试", remaining)
	}

	// 删列会连带删掉它上面的唯一索引（Postgres 行为）。
	if err := DB.Exec("ALTER TABLE api_keys DROP COLUMN key").Error; err != nil {
		return fmt.Errorf("删除 api_keys.key 明文列失败: %w", err)
	}

	common.SysLogf("[迁移] api_keys 明文列已删除，共迁移 %d 行", len(rows))
	return nil
}

// backfillAPIKeyLength 给缺少长度的行补上标准长度。
//
// 为什么需要：key_length 是后加的列，只用于列表展示时决定中间垫几个星号。
// 已经跑过明文迁移的库（明文列已删）无法再从明文量出真实长度，而这些行全部由
// GenerateTokenKey 生成、长度固定，因此按标准长度补。补的值不参与任何认证判断。
//
// 只补「有哈希但没长度」的行，空行与已有关联的行一律不碰，因此可反复执行。
func backfillAPIKeyLength() error {
	result := DB.Exec(
		"UPDATE api_keys SET key_length = ? WHERE (key_length IS NULL OR key_length = 0)"+
			" AND key_hash IS NOT NULL AND key_hash <> ''",
		apiKeyStandardLen,
	)
	if result.Error != nil {
		return fmt.Errorf("补充 api_keys.key_length 失败: %w", result.Error)
	}
	if result.RowsAffected > 0 {
		common.SysLogf("[迁移] 补充 api_keys.key_length，共 %d 行", result.RowsAffected)
	}
	return nil
}

// migratePerMTokColumnNames 修正 per_token 单价列的历史命名。
//
// GORM 的命名策略会把 MTok 拆成 m_tok：InputTextCreditsPerMTok 实际建出来的是
// input_text_credits_per_m_tok，而表注释与 ensureCreditColumnScale 使用的是
// input_text_credits_per_mtok。早期库因此出现了列不存在、注释失败、标度检查被
// 静默跳过的问题。这里在 AutoMigrate 之前把旧列重命名为统一口径，既保留数据，
// 也让模型字段（已显式 column 标签）与 SQL 侧一致。
func migratePerMTokColumnNames() error {
	if !DB.Migrator().HasTable("credit_rules") {
		return nil
	}

	pairs := []struct{ old, new string }{
		{"input_text_credits_per_m_tok", "input_text_credits_per_mtok"},
		{"image_input_credits_per_m_tok", "image_input_credits_per_mtok"},
		{"image_output_credits_per_m_tok", "image_output_credits_per_mtok"},
	}
	for _, p := range pairs {
		if !columnExists("credit_rules", p.old) {
			continue
		}
		if columnExists("credit_rules", p.new) {
			// 两列同时存在通常意味着迁移中途失败过。不擅自合并，留给人工处理。
			common.SysErrorf("[迁移] credit_rules 同时存在 %s 与 %s，跳过重命名，请人工确认数据归属",
				p.old, p.new)
			continue
		}
		// 表名与列名都是编译期常量，不来自外部输入。
		stmt := fmt.Sprintf("ALTER TABLE credit_rules RENAME COLUMN %s TO %s", p.old, p.new)
		if err := DB.Exec(stmt).Error; err != nil {
			return fmt.Errorf("重命名 credit_rules.%s 失败: %w", p.old, err)
		}
		common.SysLogf("[迁移] credit_rules.%s 已重命名为 %s", p.old, p.new)
	}
	return nil
}

// creditRuleModelIndex 是 credit_rules.model_id 上唯一索引的名字，
// 与 CreditRule.ModelID 的 gorm uniqueIndex tag 推导出的默认名一致
const creditRuleModelIndex = "idx_credit_rules_model_id"

// ensureUniqueCreditRuleIndex 把 credit_rules.model_id 上的索引升级为唯一索引。
//
// 为什么需要这个：GORM 的 AutoMigrate 只在索引「不存在」时才创建。历史库上该索引
// 是按早期的非唯一 tag 建出来的，之后加上 uniqueIndex tag 并不会让它变成唯一索引——
// AutoMigrate 看到同名索引已存在就直接跳过。于是 model_id 可以重复插入，
// 而 GetCreditRuleByModelID 用 First() 只取其中一条，产生「管理员改了 A 行、
// 实际生效的是 B 行」这类静默错配（DeleteCreditRuleByModelID 没有 status 过滤，
// 更会删错行）。
//
// 重复数据由 precheckUniqueIndexes 在 AutoMigrate 之前拦截，这里只处理索引本身。
func ensureUniqueCreditRuleIndex() error {
	var uniqueFlags []bool
	err := DB.Raw(`
		SELECT i.indisunique
		FROM pg_class c
		JOIN pg_index i ON i.indexrelid = c.oid
		WHERE c.relname = ?`, creditRuleModelIndex).Scan(&uniqueFlags).Error
	if err != nil {
		return err
	}

	// 索引不存在时 AutoMigrate 已按 uniqueIndex tag 建好，无需处理
	if len(uniqueFlags) == 0 || uniqueFlags[0] {
		return nil
	}

	common.SysLogf("[计费] %s 当前不是唯一索引，重建为唯一索引", creditRuleModelIndex)
	if err := DB.Exec("DROP INDEX IF EXISTS " + creditRuleModelIndex).Error; err != nil {
		return err
	}
	// 索引名来自常量，不涉及外部输入
	if err := DB.Exec(
		"CREATE UNIQUE INDEX " + creditRuleModelIndex + " ON credit_rules (model_id)",
	).Error; err != nil {
		return err
	}
	common.SysLogf("[计费] %s 已重建为唯一索引", creditRuleModelIndex)
	return nil
}

// creditScaleColumns 需要保证存储标度的积分列。
// 表名与列名都是字面量，不来自外部输入，因此可以安全拼进 DDL。
var creditScaleColumns = []struct{ table, column string }{
	{"users", "credits"},
	{"users", "used_credits"},
	{"tasks", "credits"},
	{"tasks", "preauth_credits"},
	{"tasks", "settled_credits"},
	{"credit_logs", "credits"},
	{"credit_rules", "base_credits"},
	{"credit_rules", "ref_image_credits"},
	{"credit_rules", "input_text_credits_per_mtok"},
	{"credit_rules", "image_input_credits_per_mtok"},
	{"credit_rules", "image_output_credits_per_mtok"},
	{"credit_rule_items", "credits"},
	{"video_credit_rules", "base_credits_per_request"},
	{"video_credit_rules", "image_credits_per_item"},
	{"video_credit_rules", "audio_credits_per_item"},
	{"video_credit_rates", "input_video_credits_per_second"},
	{"video_credit_rates", "output_credits_per_second_no_ref"},
	{"video_credit_rates", "output_credits_per_second_with_ref"},
}

// ensureCreditColumnScale 把积分列的标度补齐到 CreditStorageScale。
//
// 为什么不只改 gorm tag 交给 AutoMigrate：这些列在历史库上早已存在，AutoMigrate
// 对已有列的类型改动并不可靠，而漏改是**静默**的——列还是窄的，数据库照旧替我们
// 舍入，内存值与实际扣费对不上，界面上一切正常，只有对账时才发现差异。
//
// 只在标度确实不足时才执行 ALTER：首次会对该表做一次重写（numeric 改标度需要重写
// 数据），此后类型与标度一致，Postgres 会跳过重写。所以这几张最大的表实际只在
// 升级的那一次启动被重写，之后每次启动都是几条只读查询。
func ensureCreditColumnScale() error {
	for _, c := range creditScaleColumns {
		var info struct {
			DataType string `gorm:"column:data_type"`
			Scale    *int   `gorm:"column:numeric_scale"`
		}
		// 限定 current_schema()：不限定的话，别的 schema 下的同名表也会被命中
		err := DB.Raw(`
			SELECT data_type, numeric_scale
			FROM information_schema.columns
			WHERE table_schema = current_schema()
			  AND table_name = ? AND column_name = ?`,
			c.table, c.column).Scan(&info).Error
		if err != nil {
			return fmt.Errorf("读取 %s.%s 的列类型失败: %w", c.table, c.column, err)
		}

		// 列不存在：表还没建或已被改名，交给 AutoMigrate 处理，这里不擅自建列
		if info.DataType == "" {
			continue
		}
		// 非 numeric 属于意料之外的类型（比如被手工改成 float8），不做静默转换
		if info.DataType != "numeric" {
			common.SysErrorf("[计费] %s.%s 的类型是 %s 而非 numeric，跳过标度检查",
				c.table, c.column, info.DataType)
			continue
		}
		// 无标度（numeric 不带 (p,s)）或标度已足够，都无需处理
		if info.Scale == nil || *info.Scale >= CreditStorageScale {
			continue
		}

		common.SysLogf("[计费] 放宽 %s.%s 的标度: %d -> %d（本次会重写该表）",
			c.table, c.column, *info.Scale, CreditStorageScale)
		stmt := fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s TYPE numeric(20,%d)",
			c.table, c.column, CreditStorageScale)
		if err := DB.Exec(stmt).Error; err != nil {
			return fmt.Errorf("放宽 %s.%s 标度失败: %w", c.table, c.column, err)
		}
	}
	return nil
}

// addTableComments 为 PostgreSQL 表和字段添加注释
func addTableComments() error {
	comments := []string{
		// users 表注释
		`COMMENT ON TABLE users IS '用户表，存储系统用户信息'`,
		`COMMENT ON COLUMN users.id IS '用户唯一标识，自增主键'`,
		`COMMENT ON COLUMN users.username IS '用户名，用于登录，全局唯一'`,
		`COMMENT ON COLUMN users.password IS '密码哈希值，使用 bcrypt 加密存储'`,
		`COMMENT ON COLUMN users.display_name IS '显示名称，用于界面展示'`,
		`COMMENT ON COLUMN users.role IS '用户角色：1=普通用户, 10=管理员, 100=root'`,
		`COMMENT ON COLUMN users.status IS '用户状态：1=启用, 2=禁用, 3=已删除'`,
		`COMMENT ON COLUMN users.email IS '用户邮箱，用于通知和找回密码'`,
		`COMMENT ON COLUMN users.credits IS '用户当前积分'`,
		`COMMENT ON COLUMN users.used_credits IS '已使用积分'`,
		`COMMENT ON COLUMN users.created_at IS '记录创建时间'`,
		`COMMENT ON COLUMN users.updated_at IS '记录最后更新时间'`,

		// api_keys 表注释（原 tokens 表，已更名为 api_keys）
		`COMMENT ON TABLE api_keys IS 'API 密钥表，存储用户 API 访问密钥'`,
		`COMMENT ON COLUMN api_keys.id IS '密钥唯一标识，自增主键'`,
		`COMMENT ON COLUMN api_keys.user_id IS '所属用户ID，关联 users 表'`,
		// 这里不能写 api_keys.key：该列已被 migrateAPIKeyPlaintext 删除，
		// 老库上再对它执行 COMMENT 会报 "column does not exist"，
		// 而那看起来像迁移失败，会淹掉真正的错误。
		`COMMENT ON COLUMN api_keys.key_hash IS 'API Key 的 SHA-256，用于认证查找；明文不落库'`,
		`COMMENT ON COLUMN api_keys.key_prefix IS 'Key 前缀，仅用于列表展示'`,
		`COMMENT ON COLUMN api_keys.key_suffix IS 'Key 后缀，仅用于列表展示'`,
		`COMMENT ON COLUMN api_keys.name IS '密钥名称，便于用户识别'`,
		`COMMENT ON COLUMN api_keys.status IS '密钥状态：1=启用, 2=禁用, 3=已删除'`,
		`COMMENT ON COLUMN api_keys.expired_time IS '过期时间戳，-1 表示永不过期'`,
		`COMMENT ON COLUMN api_keys.created_at IS '记录创建时间'`,
		`COMMENT ON COLUMN api_keys.updated_at IS '记录最后更新时间'`,

		// vendors 表注释
		`COMMENT ON TABLE vendors IS '供应商表，存储 AI 模型供应商信息'`,
		`COMMENT ON COLUMN vendors.id IS '供应商唯一标识，自增主键'`,
		`COMMENT ON COLUMN vendors.name IS '供应商名称'`,
		`COMMENT ON COLUMN vendors.description IS '供应商描述'`,
		`COMMENT ON COLUMN vendors.status IS '供应商状态：1=启用, 2=禁用, 3=已删除'`,
		`COMMENT ON COLUMN vendors.created_at IS '记录创建时间'`,
		`COMMENT ON COLUMN vendors.updated_at IS '记录最后更新时间'`,

		// models 表注释
		`COMMENT ON TABLE models IS '模型表，存储可用的 AI 模型信息'`,
		`COMMENT ON COLUMN models.id IS '模型唯一标识，自增主键'`,
		`COMMENT ON COLUMN models.name IS '模型名称，全局唯一，用于 API 调用'`,
		`COMMENT ON COLUMN models.description IS '模型描述信息'`,
		`COMMENT ON COLUMN models.tags IS '模型标签，逗号分隔'`,
		`COMMENT ON COLUMN models.owner IS '模型所有者/提供商'`,
		`COMMENT ON COLUMN models.status IS '模型状态：1=启用, 2=禁用'`,
		`COMMENT ON COLUMN models.type IS '模型类型：image=图像生成, video=视频生成, text=文本生成, music=音乐生成, other=其他'`,
		`COMMENT ON COLUMN models.created_at IS '记录创建时间'`,
		`COMMENT ON COLUMN models.updated_at IS '记录最后更新时间'`,

		// credit_rules 表注释
		`COMMENT ON TABLE credit_rules IS '积分扣除规则表，存储模型的积分扣除算法'`,
		`COMMENT ON COLUMN credit_rules.id IS '规则唯一标识，自增主键'`,
		`COMMENT ON COLUMN credit_rules.model_id IS '关联的模型ID，关联 models 表，唯一'`,
		`COMMENT ON COLUMN credit_rules.rule_type IS '规则类型：per_request=按次计费, per_token=按 token 三段计费'`,
		`COMMENT ON COLUMN credit_rules.base_credits IS '基础积分（per_request 每次请求扣除；per_token 不使用，固定为 0）'`,
		`COMMENT ON COLUMN credit_rules.description IS '规则描述'`,
		`COMMENT ON COLUMN credit_rules.status IS '规则状态：1=启用, 2=禁用'`,
		`COMMENT ON COLUMN credit_rules.ref_image_credits IS '每张参考图消耗的积分，0=不计费'`,
		`COMMENT ON COLUMN credit_rules.input_text_credits_per_mtok IS 'per_token：文本输入每百万 token 的积分'`,
		`COMMENT ON COLUMN credit_rules.image_input_credits_per_mtok IS 'per_token：图片输入每百万 token 的积分'`,
		`COMMENT ON COLUMN credit_rules.image_output_credits_per_mtok IS 'per_token：图片输出每百万 token 的积分'`,
		`COMMENT ON COLUMN credit_rules.token_config IS 'per_token：预扣估算参数 JSON'`,
		`COMMENT ON COLUMN credit_rules.created_at IS '记录创建时间'`,
		`COMMENT ON COLUMN credit_rules.updated_at IS '记录最后更新时间'`,

		// credit_rule_items 表注释
		`COMMENT ON TABLE credit_rule_items IS '积分规则参数组合映射表，存储差异化计费的参数组合'`,
		`COMMENT ON COLUMN credit_rule_items.id IS '项唯一标识，自增主键'`,
		`COMMENT ON COLUMN credit_rule_items.rule_id IS '关联的规则ID，关联 credit_rules 表'`,
		`COMMENT ON COLUMN credit_rule_items.credits IS '该参数组合命中部请求时对应的积分'`,
		`COMMENT ON COLUMN credit_rule_items.created_at IS '记录创建时间'`,
		`COMMENT ON COLUMN credit_rule_items.updated_at IS '记录最后更新时间'`,

		// credit_rule_conditions 表注释
		`COMMENT ON TABLE credit_rule_conditions IS '积分规则参数组合条件表，存储每个映射项的 AND 条件'`,
		`COMMENT ON COLUMN credit_rule_conditions.id IS '条件唯一标识，自增主键'`,
		`COMMENT ON COLUMN credit_rule_conditions.item_id IS '所属映射项ID，关联 credit_rule_items 表'`,
		`COMMENT ON COLUMN credit_rule_conditions.param_path IS '标准请求字段（model, prompt, size, resolution）'`,
		`COMMENT ON COLUMN credit_rule_conditions.param_value IS '参数值（如 2K, 1024x1024）'`,
		`COMMENT ON COLUMN credit_rule_conditions.created_at IS '记录创建时间'`,
		`COMMENT ON COLUMN credit_rule_conditions.updated_at IS '记录最后更新时间'`,

		// video_credit_rules 表注释
		`COMMENT ON TABLE video_credit_rules IS '视频生成计费规则表，每个视频模型一条'`,
		`COMMENT ON COLUMN video_credit_rules.id IS '规则唯一标识，自增主键'`,
		`COMMENT ON COLUMN video_credit_rules.model_id IS '关联的模型ID，关联 models 表，唯一'`,
		`COMMENT ON COLUMN video_credit_rules.description IS '规则描述'`,
		`COMMENT ON COLUMN video_credit_rules.status IS '规则状态：1=启用, 2=禁用'`,
		`COMMENT ON COLUMN video_credit_rules.image_credits_per_item IS '每张参考图消耗的积分，0=免费'`,
		`COMMENT ON COLUMN video_credit_rules.image_free_items IS '每次请求免费的前N张参考图，0=不免费'`,
		`COMMENT ON COLUMN video_credit_rules.audio_credits_per_item IS '每个参考音频消耗的积分，0=免费'`,
		`COMMENT ON COLUMN video_credit_rules.base_credits_per_request IS '每次请求固定收取的积分，0=不收取'`,
		`COMMENT ON COLUMN video_credit_rules.base_credits_description IS '基础扣费说明，展示给用户'`,
		`COMMENT ON COLUMN video_credit_rules.created_at IS '记录创建时间'`,
		`COMMENT ON COLUMN video_credit_rules.updated_at IS '记录最后更新时间'`,

		// video_credit_rates 表注释
		`COMMENT ON TABLE video_credit_rates IS '视频计费价目表，按输出分辨率分档'`,
		`COMMENT ON COLUMN video_credit_rates.id IS '档位唯一标识，自增主键'`,
		`COMMENT ON COLUMN video_credit_rates.rule_id IS '关联的视频计费规则ID'`,
		`COMMENT ON COLUMN video_credit_rates.resolution IS '输出分辨率档位，统一大写'`,
		`COMMENT ON COLUMN video_credit_rates.input_video_credits_per_second IS '每参考视频秒消耗的积分'`,
		`COMMENT ON COLUMN video_credit_rates.output_credits_per_second_no_ref IS '不含参考视频时每秒输出消耗的积分'`,
		`COMMENT ON COLUMN video_credit_rates.output_credits_per_second_with_ref IS '含参考视频时每秒输出消耗的积分'`,
		`COMMENT ON COLUMN video_credit_rates.created_at IS '记录创建时间'`,
		`COMMENT ON COLUMN video_credit_rates.updated_at IS '记录最后更新时间'`,

		// credit_logs 表注释
		`COMMENT ON TABLE credit_logs IS '积分日志表，记录积分扣除和退还'`,
		`COMMENT ON COLUMN credit_logs.id IS '日志唯一标识，自增主键'`,
		`COMMENT ON COLUMN credit_logs.user_id IS '用户ID，关联 users 表'`,
		`COMMENT ON COLUMN credit_logs.task_id IS '关联的任务ID'`,
		`COMMENT ON COLUMN credit_logs.credits IS '变动数额（绝对值，方向由 type + remark 表达）'`,
		`COMMENT ON COLUMN credit_logs.type IS '操作类型：deduct=扣除, refund=退还, adjust=管理员调整'`,
		`COMMENT ON COLUMN credit_logs.remark IS '备注说明'`,
		`COMMENT ON COLUMN credit_logs.created_at IS '记录创建时间'`,

		// files 表注释
		`COMMENT ON TABLE files IS '文件登记表：公开结果文件 + 私有参考媒体'`,
		`COMMENT ON COLUMN files.id IS '记录唯一标识，自增主键'`,
		`COMMENT ON COLUMN files.file_id IS '文件ID，公开读取接口的访问凭证，必须随机不可猜'`,
		`COMMENT ON COLUMN files.service_type IS '对象存储服务类型，如 TENCENT_COS'`,
		`COMMENT ON COLUMN files.service_address IS '对象存储服务地址'`,
		`COMMENT ON COLUMN files.file_key IS '文件在对象存储中的 Key（pending 时为 staging key）'`,
		`COMMENT ON COLUMN files.url IS '对象规范地址；私有参考媒体不可匿名读取'`,
		`COMMENT ON COLUMN files.ttl_seconds IS '有效期（秒），仅记录写入方的原始设定'`,
		`COMMENT ON COLUMN files.created_at IS '记录创建时间'`,
		`COMMENT ON COLUMN files.expires_at IS '过期时间，NULL 表示长期有效；读取与清理以本列为准'`,
		`COMMENT ON COLUMN files.user_id IS '上传者ID；公开结果文件为0'`,
		`COMMENT ON COLUMN files.visibility IS 'public=公开结果文件, private=私有参考媒体'`,
		`COMMENT ON COLUMN files.status IS 'pending=待完成校验, ready=可用, failed=校验失败'`,
		`COMMENT ON COLUMN files.media_type IS 'image=图片, video=视频, audio=音频'`,
		`COMMENT ON COLUMN files.purpose IS 'reference=参考媒体, result=生成结果, upload=公开图片上传'`,
		`COMMENT ON COLUMN files.content_type IS '实际MIME类型'`,
		`COMMENT ON COLUMN files.bytes IS '实际对象大小（字节）'`,
		`COMMENT ON COLUMN files.duration_ms IS '视频/音频时长（毫秒）'`,
		`COMMENT ON COLUMN files.width IS '图片/视频宽度（像素）'`,
		`COMMENT ON COLUMN files.height IS '图片/视频高度（像素）'`,
		`COMMENT ON COLUMN files.media_meta IS '媒体探测结果JSON：fps、编码、容器格式等'`,
		`COMMENT ON COLUMN files.original_name IS '客户端上传时的原始文件名（已清洗）'`,
		`COMMENT ON COLUMN files.error_message IS '上传校验失败原因'`,

		// tasks 新增列
		`COMMENT ON COLUMN tasks.file_id IS '成图在 files 表中的文件ID，空表示未落库'`,
		`COMMENT ON COLUMN tasks.result_file_ids IS '多结果任务的成图文件ID数组（与上游顺序一致，空串表示该张转存失败）'`,
		`COMMENT ON COLUMN tasks.preauth_credits IS 'per_token 提交时预扣积分'`,
		`COMMENT ON COLUMN tasks.settled_credits IS 'per_token 按实际 usage 结算的积分'`,
		`COMMENT ON COLUMN tasks.credits_settled IS 'per_token 是否已完成结算'`,
		`COMMENT ON COLUMN tasks.usage_text_tokens IS '实际文本输入 token'`,
		`COMMENT ON COLUMN tasks.usage_image_input_tokens IS '实际图片输入 token'`,
		`COMMENT ON COLUMN tasks.usage_image_output_tokens IS '实际图片输出 token'`,
		`COMMENT ON COLUMN tasks.billing_snapshot IS 'per_token 提交时的计费快照 JSON'`,
		`COMMENT ON COLUMN tasks.video_billing IS '视频任务提交时的计费明细 JSON'`,

		// apps 表注释
		`COMMENT ON TABLE apps IS '客户端应用表，供升级检查接口按标识定位应用'`,
		`COMMENT ON COLUMN apps.id IS '应用唯一标识，自增主键'`,
		`COMMENT ON COLUMN apps.key IS '客户端上报的稳定标识（如 futureai-image），创建后不可修改'`,
		`COMMENT ON COLUMN apps.name IS '应用展示名称'`,
		`COMMENT ON COLUMN apps.description IS '应用备注'`,
		`COMMENT ON COLUMN apps.status IS '应用状态：1=启用, 2=禁用（禁用后公开接口按不存在处理）'`,
		`COMMENT ON COLUMN apps.created_at IS '记录创建时间'`,
		`COMMENT ON COLUMN apps.updated_at IS '记录最后更新时间'`,

		// app_releases 表注释
		`COMMENT ON TABLE app_releases IS '客户端版本发布表，保留历史版本，支持上下架'`,
		`COMMENT ON COLUMN app_releases.id IS '版本记录唯一标识，自增主键'`,
		`COMMENT ON COLUMN app_releases.app_id IS '关联的客户端应用ID，关联 apps 表'`,
		`COMMENT ON COLUMN app_releases.platform IS '平台：windows=Windows, macos=macOS'`,
		`COMMENT ON COLUMN app_releases.version IS '严格三段版本号 x.y.z，用于比较是否有更新'`,
		`COMMENT ON COLUMN app_releases.update_url IS '更新地址（网盘链接或文档页面），客户端用浏览器打开'`,
		`COMMENT ON COLUMN app_releases.release_notes IS '更新说明，展示在客户端弹窗中'`,
		`COMMENT ON COLUMN app_releases.status IS '状态：1=上架, 2=下架；公开接口取已上架的最高版本'`,
		`COMMENT ON COLUMN app_releases.created_at IS '发布时间'`,
		`COMMENT ON COLUMN app_releases.updated_at IS '记录最后更新时间'`,
	}

	// credit_rules.ref_image_params 是历史遗留列：老库里有，而新库由 AutoMigrate
	// 按当前模型建表，压根不会有这一列。无条件执行会每次启动都打一条
	// `[ERROR] ... column "ref_image_params" ... does not exist`——
	// 那看起来像是迁移失败，会把真正需要看的报错淹掉。因此先确认列存在再注释。
	if columnExists("credit_rules", "ref_image_params") {
		comments = append(comments,
			`COMMENT ON COLUMN credit_rules.ref_image_params IS '已废弃：参考图统一按标准字段 image_urls 计数，此列不再被读取'`)
	}

	for _, comment := range comments {
		if err := DB.Exec(comment).Error; err != nil {
			// 注释失败不影响正常使用，只记录警告
			common.SysError("failed to add comment: " + err.Error())
		}
	}

	return nil
}

// columnExists 判断当前 schema 下某张表是否存在指定列。
// 用于对历史遗留列做可选操作：这些列只存在于老库，新库上没有。
func columnExists(table, column string) bool {
	var count int64
	err := DB.Raw(
		`SELECT COUNT(*) FROM information_schema.columns
		 WHERE table_schema = current_schema() AND table_name = ? AND column_name = ?`,
		table, column,
	).Scan(&count).Error
	return err == nil && count > 0
}

// CloseDB 关闭数据库连接
func CloseDB() error {
	sqlDB, err := DB.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}
