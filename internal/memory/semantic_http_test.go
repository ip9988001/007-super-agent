package memory

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// TestOllamaEmbedHTTPMock 走真实 HTTP 代码路径（ollamaEmbed → POST /api/embed），
// 用 mock Ollama 服务验证 qwen3-embedding:0.6b 协议的请求与响应解析：
//   - 请求体 {model, input} 的 model 是 OpenSemantic 传入的模型名；
//   - 响应 embeddings 维度 1024（qwen3-embedding:0.6b 实际维度），Rebuild 落向量库；
//   - Search 的查询文本带 QueryInstruction 前缀，余弦召回正确页面。
func TestOllamaEmbedHTTPMock(t *testing.T) {
	const dim = 1024
	var mu sync.Mutex
	var gotModel string
	var gotInputs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/embed" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		mu.Lock()
		gotModel = req.Model
		gotInputs = append([]string(nil), req.Input...)
		mu.Unlock()
		embs := make([][]float32, len(req.Input))
		for i, text := range req.Input {
			v := make([]float32, dim)
			switch {
			case strings.Contains(text, "甲"):
				v[0] = 1
			case strings.Contains(text, "乙"):
				v[1] = 1
			default:
				v[2] = 1
			}
			embs[i] = v
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"model": req.Model, "embeddings": embs})
	}))
	defer srv.Close()

	dbPath := filepath.Join(t.TempDir(), "vectors.db")
	s, err := OpenSemantic(dbPath, srv.URL, SemanticDefaultModel)
	if err != nil {
		t.Fatalf("OpenSemantic: %v", err)
	}
	defer s.Close()
	if s.Model() != SemanticDefaultModel {
		t.Fatalf("Model=%q want %q", s.Model(), SemanticDefaultModel)
	}
	memRoot := writeTestMemory(t)
	n, err := s.Rebuild(memRoot)
	if err != nil {
		t.Fatalf("Rebuild via mock HTTP: %v", err)
	}
	if n != 3 || s.Count() != 3 || s.Dim() != dim {
		t.Fatalf("Rebuild n=%d count=%d dim=%d，want 3/3/%d", n, s.Count(), s.Dim(), dim)
	}
	mu.Lock()
	if gotModel != SemanticDefaultModel {
		mu.Unlock()
		t.Fatalf("mock 收到的 model=%q，want %q", gotModel, SemanticDefaultModel)
	}
	if len(gotInputs) != 3 {
		mu.Unlock()
		t.Fatalf("mock 收到 %d 条 input，want 3", len(gotInputs))
	}
	mu.Unlock()

	res, err := s.Search("甲是什么")
	if err != nil {
		t.Fatalf("Search via mock HTTP: %v", err)
	}
	if len(res) != 1 || res[0].Source != "wiki/concepts/甲页" || res[0].Score != 100 {
		t.Fatalf("Search 甲 = %+v，want 只有 wiki/concepts/甲页 且 Score=100", res)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(gotInputs) == 0 || !strings.HasPrefix(gotInputs[len(gotInputs)-1], QueryInstruction) {
		t.Fatalf("Search 查询应带 QueryInstruction 前缀，mock 最后一条 input=%q", gotInputs[len(gotInputs)-1])
	}
}

// TestOllamaEmbedHTTPError：Ollama 返回非 200（模型未 pull / 服务异常）时
// ollamaEmbed 必须返回带 HTTP 状态码的错误，Rebuild/Search 向上传播（Recall 降级接住）。
func TestOllamaEmbedHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"model 'qwen3-embedding:0.6b' not found"}`, http.StatusNotFound)
	}))
	defer srv.Close()
	s, err := OpenSemantic(filepath.Join(t.TempDir(), "vectors.db"), srv.URL, SemanticDefaultModel)
	if err != nil {
		t.Fatalf("OpenSemantic: %v", err)
	}
	defer s.Close()
	_, err = s.Rebuild(writeTestMemory(t))
	if err == nil {
		t.Fatal("ollama 返回 404 时 Rebuild 应报错")
	}
	if !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("错误应带 HTTP 404：%v", err)
	}
}
