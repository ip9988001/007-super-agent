package main

import (
	"testing"
	"time"

	"007-super-agent/internal/agent"
)

// 超时分档：默认 900 秒不变，只有显式给了合法值才改。

func TestTimeBudgetFromEnv(t *testing.T) {
	t.Setenv("AGENT_TIME_BUDGET_SEC", "")
	if got := timeBudgetFromEnv(); got != agent.DefaultTimeBudget {
		t.Fatalf("空值应用默认 %s，得到 %s", agent.DefaultTimeBudget, got)
	}

	t.Setenv("AGENT_TIME_BUDGET_SEC", "600")
	if got := timeBudgetFromEnv(); got != 600*time.Second {
		t.Fatalf("应取 600s，得到 %s", got)
	}

	t.Setenv("AGENT_TIME_BUDGET_SEC", "30")
	if got := timeBudgetFromEnv(); got != 30*time.Second {
		t.Fatalf("下界 30s 应生效，得到 %s", got)
	}

	for _, bad := range []string{"29", "7201", "abc", "-5"} {
		t.Setenv("AGENT_TIME_BUDGET_SEC", bad)
		if got := timeBudgetFromEnv(); got != agent.DefaultTimeBudget {
			t.Fatalf("%q 非法应回默认，得到 %s", bad, got)
		}
	}
}
