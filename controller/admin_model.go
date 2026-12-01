package controller

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/FutureAI-X/futureai-api/audioparam"
	"github.com/FutureAI-X/futureai-api/common"
	"github.com/FutureAI-X/futureai-api/imageparam"
	"github.com/FutureAI-X/futureai-api/model"
	"github.com/FutureAI-X/futureai-api/videoparam"
	"github.com/gin-gonic/gin"
)

// AdminGetModels 管理员获取模型列表
func AdminGetModels(c *gin.Context) {
	models, err := model.AdminGetModels()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "获取模型列表失败"})
		return
	}

	type modelResponse struct {
		ID             int            `json:"id"`
		Name           string         `json:"name"`
		Owner          string         `json:"owner"`
		Description    string         `json:"description"`
		Tags           string         `json:"tags"`
		Status         int            `json:"status"`
		Type           string         `json:"type"`
		ParamSpec      model.JSONText `json:"param_spec"`
		ParamSpecValid bool           `json:"param_spec_valid"`
		SortOrder      *int           `json:"sort_order"`
		CreatedAt      string         `json:"created_at"`
	}

	items := make([]modelResponse, len(models))
	for i, m := range models {
		var specErr error
		switch m.Type {
		case model.ModelTypeVideo:
			_, specErr = videoparam.ParseSpec(string(m.ParamSpec))
		case model.ModelTypeTTS:
			_, specErr = audioparam.ParseSpec(string(m.ParamSpec))
		case model.ModelTypeASR:
			specErr = errors.New("ASR 参数规格暂未实现")
		default:
			_, specErr = imageparam.ParseSpec(string(m.ParamSpec))
		}
		items[i] = modelResponse{
			ID:             m.ID,
			Name:           m.Name,
			Owner:          m.Owner,
			Description:    m.Description,
			Tags:           m.Tags,
			Status:         m.Status,
			Type:           string(m.Type),
			ParamSpec:      m.ParamSpec,
			ParamSpecValid: specErr == nil,
			SortOrder:      m.SortOrder,
			CreatedAt:      common.FormatDisplayTime(m.CreatedAt),
		}
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

// AdminReorderModelsRequest 管理端拖拽排序的完整顺序。
type AdminReorderModelsRequest struct {
	IDs []int `json:"ids"`
}

// AdminReorderModels 保存模型展示顺序。
//
// 请求里是当前列表从上到下的模型 ID；服务端先清空所有 sort_order，
// 再按顺序写入 1..N。不在请求里的模型（例如拖拽期间新建的）会保持 NULL，
// 排在所有已排序模型之后。
func AdminReorderModels(c *gin.Context) {
	var req AdminReorderModelsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求参数无效"})
		return
	}
	if msg := validateReorderIDs(req.IDs); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": msg})
		return
	}

	if err := model.ReorderModels(req.IDs); err != nil {
		if errors.Is(err, model.ErrModelNotFound) {
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": "模型列表已变化，请刷新后重试"})
			return
		}
		common.SysErrorf("[AdminReorderModels] 保存排序失败: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存排序失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "排序已保存"})
}

// validateReorderIDs 校验拖拽排序的 ID 列表，返回空串表示合法。
func validateReorderIDs(ids []int) string {
	if len(ids) == 0 {
		return "请提供完整的模型顺序"
	}
	seen := make(map[int]struct{}, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return "模型 ID 无效"
		}
		if _, ok := seen[id]; ok {
			return "模型顺序中存在重复 ID"
		}
		seen[id] = struct{}{}
	}
	return ""
}

// AdminResetModelOrder 恢复默认排序（清空所有 sort_order）。
func AdminResetModelOrder(c *gin.Context) {
	if err := model.ResetModelOrder(); err != nil {
		common.SysErrorf("[AdminResetModelOrder] 恢复默认排序失败: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "恢复默认排序失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "已恢复默认排序"})
}

// AdminCreateModelRequest 创建模型请求
type AdminCreateModelRequest struct {
	Name        string `json:"name" binding:"required"`
	Owner       string `json:"owner" binding:"required"`
	Description string `json:"description"`
	Tags        string `json:"tags"`
	// 类型必填：它在数据库层有默认值（给存量回填用的 image），
	// 不在这里强制显式选择的话，漏选会静默变成图像模型。
	Type string `json:"type" binding:"required"`
}

// AdminCreateModel 创建模型
func AdminCreateModel(c *gin.Context) {
	var req AdminCreateModelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请填写完整信息"})
		return
	}

	if !model.IsValidModelType(model.ModelType(req.Type)) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "模型类型无效"})
		return
	}

	m := model.Model{
		Name:        req.Name,
		Owner:       req.Owner,
		Description: req.Description,
		Tags:        req.Tags,
		Type:        model.ModelType(req.Type),
		Status:      1,
	}

	if err := model.CreateModel(&m); err != nil {
		common.SysErrorf("[AdminCreateModel] 创建模型失败: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "创建模型失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "模型创建成功"})
}

// AdminUpdateModelRequest 更新模型请求（部分更新，空值表示不修改）
type AdminUpdateModelRequest struct {
	Name        string `json:"name"`
	Owner       string `json:"owner"`
	Description string `json:"description"`
	Tags        string `json:"tags"`
	// 这里不需要指针：类型永不为空串，所以下面的 `!= ""` 正好表达「本次不修改」
	Type string `json:"type"`
}

// AdminUpdateModel 更新模型
func AdminUpdateModel(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "无效的模型ID"})
		return
	}

	var req AdminUpdateModelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求参数无效"})
		return
	}

	// 类型先校验再进 updates：它是参考图加价的判定依据，写进非法值会让扣费静默偏离
	if req.Type != "" && !model.IsValidModelType(model.ModelType(req.Type)) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "模型类型无效"})
		return
	}

	updates := map[string]interface{}{}
	if req.Name != "" {
		updates["name"] = req.Name
	}
	if req.Owner != "" {
		updates["owner"] = req.Owner
	}
	if req.Type != "" {
		// UpdateModel 收的是 map，GORM 用 key 当列名，所以 key 必须是 "type"
		updates["type"] = req.Type
	}
	if req.Description != "" {
		updates["description"] = req.Description
	}
	if req.Tags != "" {
		updates["tags"] = req.Tags
	}

	if len(updates) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "没有需要更新的字段"})
		return
	}

	if err := model.UpdateModel(id, updates); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "更新模型失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "模型更新成功"})
}

// AdminUpdateModelParamSpec 更新图像或视频模型的参数规格。
func AdminUpdateModelParamSpec(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "无效的模型ID"})
		return
	}

	m, err := model.GetModelByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "模型不存在"})
		return
	}
	if m.Type != model.ModelTypeImage && m.Type != model.ModelTypeVideo && m.Type != model.ModelTypeTTS {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "仅图像、视频或语音合成模型支持参数配置"})
		return
	}

	var req struct {
		ParamSpec json.RawMessage `json:"param_spec"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求参数无效"})
		return
	}
	if req.ParamSpec == nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "缺少 param_spec"})
		return
	}

	raw := string(req.ParamSpec)
	if raw == "null" {
		if err := model.UpdateModelParamSpec(m.ID, nil); err != nil {
			common.SysErrorf("[AdminUpdateModelParamSpec] 清除规格失败: modelID=%d, err=%v", m.ID, err)
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存失败"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "message": "参数配置已清除"})
		return
	}

	switch m.Type {
	case model.ModelTypeVideo:
		spec, err := videoparam.ParseSpec(raw)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
		// 分辨率同时出现在参数规格与计费价目表里，两边必须一致，
		// 否则客户端展示的选项可能提交后被计费拒绝（或反之）。
		if err := ensureVideoResolutionConsistency(m.ID, spec.ResolutionOptions()); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
	case model.ModelTypeTTS:
		if _, err := audioparam.ParseSpec(raw); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
	default:
		if _, err := imageparam.ParseSpec(raw); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
	}
	if err := model.UpdateModelParamSpec(m.ID, &raw); err != nil {
		common.SysErrorf("[AdminUpdateModelParamSpec] 保存规格失败: modelID=%d, err=%v", m.ID, err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "参数配置已保存"})
}

// AdminUpdateModelStatus 更新模型状态
func AdminUpdateModelStatus(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "无效的模型ID"})
		return
	}

	var req struct {
		Status int `json:"status" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "状态值无效"})
		return
	}

	if req.Status != 1 && req.Status != 2 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "状态值必须为 1(启用) 或 2(禁用)"})
		return
	}

	if err := model.UpdateModelStatus(id, req.Status); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "更新状态失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "状态已更新"})
}

// AdminDeleteModel 删除模型
func AdminDeleteModel(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "无效的模型ID"})
		return
	}

	if err := model.DeleteModel(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "删除模型失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "模型已删除"})
}
