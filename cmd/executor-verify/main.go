package main

import (
	"fmt"
	"log"
	"os"
	"time"

	"007-super-agent/internal/executor"
	"007-super-agent/internal/ledger"
)

func main() {
	dir, _ := os.MkdirTemp("", "exec-verify")
	defer os.RemoveAll(dir)
	l, err := ledger.Open(dir + "/ledger.db")
	if err != nil {
		log.Fatal(err)
	}
	defer ledger.Close(l)
	ex := &executor.Executor{Ledger: l}
	r, _, err := ex.Run(executor.RunRequest{TaskID: "v1", SessionID: "s1", Argv: []string{"echo", "hi"}, Timeout: 10 * time.Second})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("echo exit=%d stdout=%q\n", r.ExitCode, r.StdoutTail)
	_, h, err := ex.Run(executor.RunRequest{TaskID: "v2", SessionID: "s1", Argv: []string{"sleep", "40"}, Timeout: 60 * time.Second})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("sleep40 handle in %s task=%s\n", time.Since(h.StartedAt), h.TaskID)
	h.Cancel()
	_, _ = h.Wait()
	tmp := dir + "/del.txt"
	_ = os.WriteFile(tmp, []byte("x"), 0600)
	r, _, err = ex.Run(executor.RunRequest{TaskID: "v3", SessionID: "s1", Argv: []string{"rm", tmp}, Timeout: 10 * time.Second})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("rm exit=%d\n", r.ExitCode)
}
