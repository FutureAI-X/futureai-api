package controller_test

import (
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/FutureAI-X/futureai-api/common"
	"github.com/FutureAI-X/futureai-api/controller"
	"github.com/FutureAI-X/futureai-api/middleware"
	"github.com/FutureAI-X/futureai-api/model"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// 确认 /info 每次都重新鉴权，且同一请求只查询一次用户。
func TestUserInfoQuery(t *testing.T) {
	dsn := os.Getenv("LOG_TEST_DSN")
	if dsn == "" {
		t.Skip("set LOG_TEST_DSN to a PostgreSQL test database")
	}
	t.Setenv("JWT_SECRET", strings.Repeat("test-only-", 6))
	db, err := gorm.Open(postgres.Open(dsn))
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	old := model.DB
	model.DB = tx
	defer func() { model.DB = old }()
	if err := tx.Exec("CREATE TEMP TABLE users(id int primary key, username text, status int, role int, token_version int, credits numeric)").Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec("INSERT INTO users VALUES (1,'current',1,1,0,123)").Error; err != nil {
		t.Fatal(err)
	}
	queries := 0
	if err := tx.Callback().Query().After("gorm:query").Register("test:count", func(*gorm.DB) { queries++ }); err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.GET("/info", middleware.UserAuth(), controller.GetUserInfo)
	token, err := common.GenerateToken(1, "old", 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		update   string
		status   int
		contains string
	}{
		{"", 200, `"username":"current"`},
		{"UPDATE users SET credits=456", 200, `"credits":456`},
		{"UPDATE users SET status=2", 403, ""},
		{"UPDATE users SET status=1, token_version=1", 401, ""},
	} {
		if tc.update != "" {
			if err := tx.Exec(tc.update).Error; err != nil {
				t.Fatal(err)
			}
		}
		queries = 0
		req := httptest.NewRequest("GET", "/info", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if queries != 1 || rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.contains) {
			t.Fatalf("queries=%d status=%d body=%s", queries, rec.Code, rec.Body.String())
		}
	}
}
