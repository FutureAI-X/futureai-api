package controller

import (
	"net/http"

	"github.com/FutureAI-X/futureai-api/model"
	"github.com/gin-gonic/gin"
	"golang.org/x/sync/singleflight"
)

// 公开定价对所有访客一致，仅合并并发查询，不跨请求批次缓存价格。
var pricingRequests singleflight.Group

// GetPricing 获取模型定价信息
func GetPricing(c *gin.Context) {
	models, err, _ := pricingRequests.Do("pricing", func() (any, error) {
		return model.GetPricingModels()
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "获取模型列表失败",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"models": models,
		},
	})
}
