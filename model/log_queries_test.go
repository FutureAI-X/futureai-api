package model

import (
	"os"
	"testing"
	"time"
)

// 只在单独指定测试库时运行。临时表和数据随事务回滚。
func TestLogQueries(t *testing.T) {
	dsn := os.Getenv("LOG_TEST_DSN")
	if dsn == "" {
		t.Skip("set LOG_TEST_DSN to a PostgreSQL test database")
	}
	db, err := openPostgreSQL(dsn)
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
	old := DB
	DB = tx
	defer func() { DB = old }()
	err = tx.Exec(`
 CREATE TEMP TABLE users(id int primary key, username text);
 CREATE TEMP TABLE models(id int primary key, name text);
 CREATE TEMP TABLE tasks(id int primary key,task_id text,user_id int,model_id int,status text,credits numeric,credits_refunded boolean,created_at timestamp,updated_at timestamp,request_body text,vendor_response text,query_response text,deleted_at timestamp);
 CREATE TEMP TABLE credit_logs(id int primary key,user_id int,task_id text,credits numeric,type text,remark text,created_at timestamp);
 INSERT INTO users SELECT i,'user'||i FROM generate_series(1,10000) i;
 INSERT INTO models SELECT i,'model'||i FROM generate_series(1,100) i;
 INSERT INTO tasks SELECT i,'task'||i,i%20+1,i%100+1,'completed',1.25,false,now(),now(),repeat('x',16384),'vendor','query' FROM generate_series(1,1000) i;
 INSERT INTO credit_logs SELECT id,user_id,task_id,credits,'deduct','test',created_at FROM tasks;
 ALTER TABLE tasks ADD COLUMN error_code text, ADD COLUMN error_message text;
 CREATE TEMP TABLE vendors(id int primary key,name text,status int);
 CREATE TEMP TABLE vendor_models(id int primary key,vendor_id int,model_id int,status int);
 INSERT INTO vendors VALUES (1,'active',1),(2,'disabled',2);
 INSERT INTO vendor_models VALUES (1,1,1,1),(2,2,1,1);
 ALTER TABLE models ADD COLUMN owner text DEFAULT 'test', ADD COLUMN status int DEFAULT 1, ADD COLUMN sort_order int;
 UPDATE models SET status=2 WHERE id=100;
 ANALYZE users; ANALYZE tasks; ANALYZE models; ANALYZE credit_logs;
 `).Error
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"task", "credit"} {
		start := time.Now()
		for i := 0; i < 10; i++ {
			if kind == "task" {
				rows, n, e := GetTaskLogs(1, 20, "", 0)
				if e != nil || n != 1000 || len(rows) != 20 || rows[0].Username != "user1" || rows[0].ModelName != "model1" || rows[0].Credits != 1.25 || rows[0].RequestBody != "" || rows[0].VendorResponse != "" || rows[0].QueryResponse != "" {
					t.Fatalf("task list: %v total=%d", e, n)
				}
			} else {
				rows, n, e := GetAllCreditLogs(1, 20, 0)
				if e != nil || n != 1000 || len(rows) != 20 || rows[0].Username != "user1" {
					t.Fatalf("credit list: %v total=%d", e, n)
				}
			}
		}
		t.Logf("%s mean per page: %s", kind, time.Since(start)/10)
	}

	tasks, total, err := GetTaskLogsByUserID(1, 2, 10, "completed")
	if err != nil || total != 50 || len(tasks) != 10 || tasks[0].ID != 800 || tasks[0].ModelName != "model1" || tasks[0].Username != "" {
		t.Fatalf("user tasks: %v total=%d", err, total)
	}
	if _, n, e := GetTaskLogsByUserID(0, 1, 10, ""); e != nil || n != 0 {
		t.Fatalf("zero user: %v total=%d", e, n)
	}
	logs, total, err := GetCreditLogsByUserID(1, 2, 10)
	if err != nil || total != 50 || len(logs) != 10 || logs[0].ID != 800 || logs[0].Username != "user1" {
		t.Fatalf("user credits: %v total=%d", err, total)
	}
	detail, err := GetTaskByID(1000)
	if err != nil || detail.Username != "user1" || detail.VendorResponse != "vendor" {
		t.Fatalf("admin detail: %v", err)
	}
	personal, err := GetUserTaskDetail(1000)
	if err != nil || personal.UserID != 1 || len(personal.RequestBody) != 16384 || personal.VendorResponse != "" {
		t.Fatalf("user detail: %v", err)
	}
	vendors, models, err := VendorModelOptions()
	if err != nil || len(vendors) != 1 || vendors[0].Name != "active" || len(models) != 99 || models[0].Owner != "test" {
		t.Fatalf("vendor options: %v", err)
	}
	items, err := AdminGetVendorModels()
	if err != nil || len(items) != 2 || items[0].VendorName != "active" || items[1].VendorName != "" || items[0].ModelName != "model1" {
		t.Fatalf("vendor models: %v %+v", err, items)
	}
	enabled, err := GetEnabledVendorModelsByModelID(1)
	if err != nil || len(enabled) != 1 || enabled[0].VendorID != 1 {
		t.Fatalf("routing: %v %+v", err, enabled)
	}
	if err := tx.Exec(`UPDATE tasks SET deleted_at=now() WHERE id=1000; UPDATE tasks SET model_id=0,user_id=0,status='failed' WHERE id=999`).Error; err != nil {
		t.Fatal(err)
	}
	tasks, total, err = GetTaskLogs(1, 20, "failed", 0)
	if err != nil || total != 1 || len(tasks) != 1 || tasks[0].ID != 999 || tasks[0].ModelName != "" || tasks[0].Username != "" {
		t.Fatalf("missing references: %v total=%d", err, total)
	}
	if _, n, e := GetTaskLogs(1, 20, "", 1); e != nil || n != 49 {
		t.Fatalf("soft delete: %v total=%d", e, n)
	}
}
