package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"007-super-agent/internal/account"
)

type fakeAccount struct{}

func (fakeAccount) Get() account.Balance {
	return account.Balance{Available: true, Currency: "CNY", Total: "108.88"}
}

type fakeTasks struct{}

func (fakeTasks) Steps(taskID string) any {
	if taskID != "t1" {
		return nil
	}
	return []map[string]any{{"tool_id": "cap-ops-bash", "exit_code": 0}}
}

func (fakeTasks) Files(taskID string) any {
	return []map[string]any{{"name": "reply.md", "size": 10}}
}

func (fakeTasks) Step(taskID string, n int) ([]byte, bool) {
	if taskID == "t1" && n == 1 {
		return []byte("step-1 output"), true
	}
	return nil, false
}

func (fakeTasks) ReadFile(taskID, name string) ([]byte, bool) {
	if taskID == "t1" && name == "reply.md" {
		return []byte("hello"), true
	}
	return nil, false
}

// GET /account 返回余额；GET /tasks/<id>/steps 返回步骤；不存在 404。
func TestAccountAndTaskRoutes(t *testing.T) {
	g := New(nil, nil, func(Envelope) string { return "done" })
	mux := http.NewServeMux()
	mux.Handle("/", g)

	// 未注入：404
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/account", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("未注入应 404，实际 %d", rec.Code)
	}

	g.SetAccountView(fakeAccount{})
	g.SetTaskView(fakeTasks{})

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/account", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("余额应 200，实际 %d", rec.Code)
	}
	var b account.Balance
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil || b.Total != "108.88" {
		t.Fatalf("余额 JSON 不对：%v %s", err, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tasks/t1/steps", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("步骤应 200，实际 %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tasks/nope/steps", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("不存在应 404，实际 %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tasks/t1/files", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("文件应 200，实际 %d", rec.Code)
	}
}
