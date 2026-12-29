//go:build !windows

package selfevolve

// selfEvolveValidEntryPoint 返回一个探针必过的新 entry_point（Unix：true 在 PATH 上）。
func selfEvolveValidEntryPoint() string { return "true" }
