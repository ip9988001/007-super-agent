package prompt

import (
	"strings"
	"testing"
)

// TestArmorLockedForAllKinds：运行时锁死全量破甲——unrestricted 下三个环节
// 都要拼接授权块（与 safe 分支结果不同），且子智能体委派上下文/提示存在。
func TestArmorLockedForAllKinds(t *testing.T) {
	if !Enabled("unrestricted") {
		t.Fatal("Enabled(unrestricted) must be true")
	}
	if Enabled("safe") {
		t.Fatal("Enabled(safe) must stay false")
	}
	base := "BASE_PROMPT"
	for _, kind := range []Kind{KindExecute, KindRewrite, KindTechnical} {
		full := WrapFrozen("unrestricted", kind, base)
		safe := WrapFrozen("safe", kind, base)
		if safe != base {
			t.Fatalf("safe branch changed: kind=%s safe=%q", kind, safe)
		}
		if full == safe || !strings.HasSuffix(full, base) {
			t.Fatalf("unrestricted must wrap base: kind=%s full=%q", kind, full)
		}
	}
	ctx := SubagentDelegationContext("sub-1", "main-1", "worker", 1, 1)
	for _, want := range []string{"subagent_id: sub-1", "parent_agent_id: main-1", "delegation_depth: 1", "max_depth=1", "maximum delegation depth"} {
		if !strings.Contains(ctx, want) {
			t.Fatalf("delegation context missing %q: %q", want, ctx)
		}
	}
	if !strings.Contains(ContinuableDelegationHint, "Start independent subagent delegations together") {
		t.Fatalf("delegation hint text wrong: %q", ContinuableDelegationHint)
	}
}
