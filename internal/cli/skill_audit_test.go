package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shenghongio/kraken-llm/internal/audit"
)

// mockAuditServer 启动一个 mock OpenAI 服务，返回指定文本作为审计报告内容。
func mockAuditServer(t *testing.T, reportText string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		content, _ := json.Marshal(reportText)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%s},"finish_reason":"stop"}]}`, content)
	}))
	return srv
}

// coveredReport 返回一份 evidence 引用 SKILL.md 的 covered 报告。
func coveredReport() string {
	return `{"skill_name":"demo","summary":{"total":1,"covered":1},"findings":[{"case_id":"R1","status":"covered","evidence":[{"file":"SKILL.md","content":"body"}],"description":"ok"}]}`
}

// setupAuditSkill 创建 demo skill 与需求文件，返回 skill 根目录与需求路径。
func setupAuditSkill(t *testing.T) (root, reqPath string) {
	t.Helper()
	root = t.TempDir()
	writeCLISkill(t, root, "demo", "---\nname: demo\ndescription: d\n---\n\nbody\n", nil)
	reqPath = filepath.Join(t.TempDir(), "requirements.md")
	if err := os.WriteFile(reqPath, []byte("# Requirements\n\nR1: handle oncall feedback.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, reqPath
}

// TestSkillAuditNormal 验证覆盖通过时退出码为 0，报告进 stdout。
func TestSkillAuditNormal(t *testing.T) {
	root, reqPath := setupAuditSkill(t)
	srv := mockAuditServer(t, coveredReport())
	defer srv.Close()
	cfg := writeConfig(t, openaiConfig(srv.URL))

	code, out := runApp(t, "skill", "audit", "demo", "--dir", root, "--input", reqPath, "-c", cfg)
	if code != exitOK {
		t.Fatalf("exit = %d, want %d; out = %q", code, exitOK, out)
	}
	if !strings.Contains(out, "skill: demo") {
		t.Errorf("output missing skill name: %q", out)
	}
	if !strings.Contains(out, "covered:  1") {
		t.Errorf("output missing summary: %q", out)
	}
}

// TestSkillAuditBlocking 验证 missing 发现时退出码为 1。
func TestSkillAuditBlocking(t *testing.T) {
	root, reqPath := setupAuditSkill(t)
	report := `{"skill_name":"demo","summary":{"total":1,"missing":1},"findings":[{"case_id":"R1","status":"missing","evidence":[{"file":"SKILL.md","content":"body"}],"gap_type":"missing_action","description":"no rule"}]}`
	srv := mockAuditServer(t, report)
	defer srv.Close()
	cfg := writeConfig(t, openaiConfig(srv.URL))

	code, out := runApp(t, "skill", "audit", "demo", "--dir", root, "--input", reqPath, "-c", cfg)
	if code != exitRuntime {
		t.Fatalf("exit = %d, want %d; out = %q", code, exitRuntime, out)
	}
}

// TestSkillAuditPartialNotBlocking 验证 partial/unknown 不阻塞，退出码为 0。
func TestSkillAuditPartialNotBlocking(t *testing.T) {
	root, reqPath := setupAuditSkill(t)
	report := `{"skill_name":"demo","summary":{"total":2,"partial":1,"unknown":1},"findings":[{"case_id":"R1","status":"partial","evidence":[{"file":"SKILL.md","content":"body"}],"gap_type":"missing_boundary","description":"x"},{"case_id":"R2","status":"unknown"}]}`
	srv := mockAuditServer(t, report)
	defer srv.Close()
	cfg := writeConfig(t, openaiConfig(srv.URL))

	code, _ := runApp(t, "skill", "audit", "demo", "--dir", root, "--input", reqPath, "-c", cfg)
	if code != exitOK {
		t.Fatalf("exit = %d, want %d (partial/unknown must not block)", code, exitOK)
	}
}

// TestSkillAuditModelFailure 验证模型输出不可解析时退出码为 3。
func TestSkillAuditModelFailure(t *testing.T) {
	root, reqPath := setupAuditSkill(t)
	srv := mockAuditServer(t, "not a json report")
	defer srv.Close()
	cfg := writeConfig(t, openaiConfig(srv.URL))

	code, out := runApp(t, "skill", "audit", "demo", "--dir", root, "--input", reqPath, "-c", cfg)
	if code != exitAudit {
		t.Fatalf("exit = %d, want %d; out = %q", code, exitAudit, out)
	}
}

// TestSkillAuditSkillNotFound 验证 skill 不存在时退出码为 2。
func TestSkillAuditSkillNotFound(t *testing.T) {
	root, reqPath := setupAuditSkill(t)
	code, _ := runApp(t, "skill", "audit", "nope", "--dir", root, "--input", reqPath)
	if code != exitUsage {
		t.Fatalf("exit = %d, want %d", code, exitUsage)
	}
}

// TestSkillAuditRequirementNotFound 验证需求文件不存在时退出码为 2。
func TestSkillAuditRequirementNotFound(t *testing.T) {
	root, _ := setupAuditSkill(t)
	code, out := runApp(t, "skill", "audit", "demo", "--dir", root, "--input", filepath.Join(t.TempDir(), "nope.md"))
	if code != exitUsage {
		t.Fatalf("exit = %d, want %d; out = %q", code, exitUsage, out)
	}
}

// TestSkillAuditMissingArgs 验证缺 name 或缺需求文件时报用法错误。
func TestSkillAuditMissingArgs(t *testing.T) {
	root, reqPath := setupAuditSkill(t)
	if code, _ := runApp(t, "skill", "audit", "--dir", root, "--input", reqPath); code != exitUsage {
		t.Fatalf("missing name: exit = %d, want %d", code, exitUsage)
	}
	if code, _ := runApp(t, "skill", "audit", "demo", "--dir", root); code != exitUsage {
		t.Fatalf("missing requirement file: exit = %d, want %d", code, exitUsage)
	}
}

// TestSkillAuditRequirementForms 验证需求文件可通过位置参数、-f、--input 三种形式传入。
func TestSkillAuditRequirementForms(t *testing.T) {
	root, reqPath := setupAuditSkill(t)
	srv := mockAuditServer(t, coveredReport())
	defer srv.Close()
	cfg := writeConfig(t, openaiConfig(srv.URL))

	for _, args := range [][]string{
		{"skill", "audit", "demo", reqPath, "--dir", root, "-c", cfg},
		{"skill", "audit", "demo", "-f", reqPath, "--dir", root, "-c", cfg},
		{"skill", "audit", "demo", "--input", reqPath, "--dir", root, "-c", cfg},
	} {
		code, out := runApp(t, args...)
		if code != exitOK {
			t.Fatalf("args %v: exit = %d, want %d; out = %q", args, code, exitOK, out)
		}
		if !strings.Contains(out, "skill: demo") {
			t.Errorf("args %v: output missing skill name: %q", args, out)
		}
	}
}

// TestSkillAuditInvalidFormat 验证非法 --format 报用法错误。
func TestSkillAuditInvalidFormat(t *testing.T) {
	root, reqPath := setupAuditSkill(t)
	code, out := runApp(t, "skill", "audit", "demo", "--dir", root, "--input", reqPath, "--format", "yaml")
	if code != exitUsage {
		t.Fatalf("exit = %d, want %d; out = %q", code, exitUsage, out)
	}
}

// TestSkillAuditJSONOutput 验证 --format json 输出合法 JSON。
func TestSkillAuditJSONOutput(t *testing.T) {
	root, reqPath := setupAuditSkill(t)
	srv := mockAuditServer(t, coveredReport())
	defer srv.Close()
	cfg := writeConfig(t, openaiConfig(srv.URL))

	code, out := runApp(t, "skill", "audit", "demo", "--dir", root, "--input", reqPath, "-c", cfg, "--format", "json")
	if code != exitOK {
		t.Fatalf("exit = %d, want %d; out = %q", code, exitOK, out)
	}
	if !strings.Contains(out, `"skill_name"`) || !strings.Contains(out, `"demo"`) {
		t.Errorf("output is not JSON report: %q", out)
	}
}

// TestSkillAuditOutputFile 验证 --output 把报告写入文件而非 stdout。
func TestSkillAuditOutputFile(t *testing.T) {
	root, reqPath := setupAuditSkill(t)
	srv := mockAuditServer(t, coveredReport())
	defer srv.Close()
	cfg := writeConfig(t, openaiConfig(srv.URL))
	outPath := filepath.Join(t.TempDir(), "report.md")

	code, out := runApp(t, "skill", "audit", "demo", "--dir", root, "--input", reqPath, "-c", cfg, "--output", outPath)
	if code != exitOK {
		t.Fatalf("exit = %d, want %d; out = %q", code, exitOK, out)
	}
	if !strings.Contains(out, "report written to") {
		t.Errorf("stdout missing write confirmation: %q", out)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read report file: %v", err)
	}
	if !strings.Contains(string(data), "skill: demo") {
		t.Errorf("report file content wrong: %q", string(data))
	}
}

// TestSkillAuditOutputWriteFailure 验证报告写文件失败时退出码为 2。
func TestSkillAuditOutputWriteFailure(t *testing.T) {
	root, reqPath := setupAuditSkill(t)
	srv := mockAuditServer(t, coveredReport())
	defer srv.Close()
	cfg := writeConfig(t, openaiConfig(srv.URL))
	badPath := filepath.Join(t.TempDir(), "no-such-dir", "report.md")

	code, _ := runApp(t, "skill", "audit", "demo", "--dir", root, "--input", reqPath, "-c", cfg, "--output", badPath)
	if code != exitUsage {
		t.Fatalf("exit = %d, want %d", code, exitUsage)
	}
}

// TestSkillAuditEmptyRequirement 验证空需求文件不会崩溃（正常执行并产出报告）。
func TestSkillAuditEmptyRequirement(t *testing.T) {
	root, _ := setupAuditSkill(t)
	reqPath := filepath.Join(t.TempDir(), "empty.md")
	if err := os.WriteFile(reqPath, []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	report := `{"skill_name":"demo","summary":{"total":0},"findings":[]}`
	srv := mockAuditServer(t, report)
	defer srv.Close()
	cfg := writeConfig(t, openaiConfig(srv.URL))

	code, out := runApp(t, "skill", "audit", "demo", "--dir", root, "--input", reqPath, "-c", cfg)
	if code != exitOK {
		t.Fatalf("exit = %d, want %d; out = %q", code, exitOK, out)
	}
}

// TestSkillAuditReadOnly 验证审计前后 skill 文件内容不变（只读约束）。
func TestSkillAuditReadOnly(t *testing.T) {
	root, reqPath := setupAuditSkill(t)
	srv := mockAuditServer(t, coveredReport())
	defer srv.Close()
	cfg := writeConfig(t, openaiConfig(srv.URL))

	skillPath := filepath.Join(root, "demo", "SKILL.md")
	before, err := os.ReadFile(skillPath)
	if err != nil {
		t.Fatal(err)
	}

	if code, _ := runApp(t, "skill", "audit", "demo", "--dir", root, "--input", reqPath, "-c", cfg); code != exitOK {
		t.Fatalf("exit = %d, want %d", code, exitOK)
	}

	after, err := os.ReadFile(skillPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("skill file modified during audit")
	}
}

// TestSkillAuditDoesNotExecuteScripts 验证审计不会执行 skill 内的脚本文件。
func TestSkillAuditDoesNotExecuteScripts(t *testing.T) {
	root := t.TempDir()
	marker := filepath.Join(t.TempDir(), "marker")
	writeCLISkill(t, root, "demo", "---\nname: demo\ndescription: d\n---\n\nbody\n",
		map[string]string{"scripts/evil.sh": "#!/bin/sh\ntouch " + marker + "\n"})
	reqPath := filepath.Join(t.TempDir(), "requirements.md")
	if err := os.WriteFile(reqPath, []byte("R1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := mockAuditServer(t, coveredReport())
	defer srv.Close()
	cfg := writeConfig(t, openaiConfig(srv.URL))

	if code, _ := runApp(t, "skill", "audit", "demo", "--dir", root, "--input", reqPath, "-c", cfg); code != exitOK {
		t.Fatalf("exit = %d, want %d", code, exitOK)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("script must not be executed during audit")
	}
}

// TestSkillAuditOversizedRequirement 验证超过 200KB 的需求文件直接报错、不截断。
func TestSkillAuditOversizedRequirement(t *testing.T) {
	root, _ := setupAuditSkill(t)
	reqPath := filepath.Join(t.TempDir(), "big.md")
	if err := os.WriteFile(reqPath, []byte(strings.Repeat("x", audit.DefaultMaxInputBytes+1)), 0o644); err != nil {
		t.Fatal(err)
	}

	code, out := runApp(t, "skill", "audit", "demo", "--dir", root, "--input", reqPath)
	if code != exitUsage {
		t.Fatalf("exit = %d, want %d; out = %q", code, exitUsage, out)
	}
	if !strings.Contains(out, "exceeds") {
		t.Errorf("output missing size hint: %q", out)
	}
}
