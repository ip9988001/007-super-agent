// registry-sync 薄壳：参数解析后交给 internal/registrysync。
package main

import (
	"flag"
	"log"
	"os"

	"007-super-agent/internal/llm"
	"007-super-agent/internal/registrysync"
)

func main() {
	dataDir := flag.String("data", "data", "data 目录")
	only := flag.String("only", "", "只处理某大类")
	dry := flag.Bool("dry", false, "只打印不写库")
	missing := flag.Bool("missing", false, "只处理 when_to_use 为空的")
	scan := flag.Bool("scan", false, "扫描新工具")
	auto := flag.Bool("auto", false, "scan 时自动注册")
	limit := flag.Int("limit", 20, "auto 候选上限")
	flag.Parse()

	apiKey, ok := llm.ResolveAPIKey()
	if !ok {
		log.Fatalf("缺 DEEPSEEK_API_KEY")
	}
	model := os.Getenv("WORKER_MODEL")
	if model == "" {
		model = "deepseek-flash"
	}
	lc := llm.New(model, apiKey)
	if _, err := registrysync.Run(registrysync.Options{
		DataDir: *dataDir, Only: *only, Dry: *dry,
		Missing: *missing, Scan: *scan, Auto: *auto, Limit: *limit,
	}, lc); err != nil {
		log.Fatalf("registry-sync: %v", err)
	}
}
