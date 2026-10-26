package ferramentas

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// Spec 2026-10-15 memória e disco, D19, D20 e D22.

func TestMontarArgsTiraOClaudeMDGlobal(t *testing.T) {
	// Medido na Task 0: com project,local o ~/.claude/CLAUDE.md do Arthur sai e
	// a assinatura continua funcionando.
	args := MontarArgs("faz X", "", false)
	i := slices.Index(args, "--setting-sources")
	if i < 0 || i+1 >= len(args) || args[i+1] != "project,local" {
		t.Errorf("args = %v, queria --setting-sources project,local", args)
	}
}

func executarComPrompt(t *testing.T, prompt, resultado string) ([]string, string) {
	t.Helper()
	var recebidos []string
	saidaJSON, _ := json.Marshal(map[string]any{"result": resultado, "is_error": false})
	c := &ClaudeCode{
		Diretorio: "/padrao",
		Prompt:    prompt,
		Executor: func(_ context.Context, _ string, args []string) ([]byte, error) {
			recebidos = args
			return saidaJSON, nil
		},
	}
	saida, err := c.Executar(context.Background(), map[string]any{"instrucao": "faz X"})
	if err != nil {
		t.Fatal(err)
	}
	return recebidos, saida
}

func TestClaudeCodeLevaOPromptProprio(t *testing.T) {
	prompt := "Responda em português.\nSem caveman."
	args, _ := executarComPrompt(t, prompt, "ok")
	i := slices.Index(args, "--append-system-prompt")
	if i < 0 || i+1 >= len(args) || args[i+1] != prompt {
		t.Errorf("args = %q, queria --append-system-prompt com o texto exato", args)
	}

	args, _ = executarComPrompt(t, "", "ok")
	if slices.Contains(args, "--append-system-prompt") {
		t.Errorf("sem prompt, a flag não deveria ir: %v", args)
	}
}

func TestClaudeCodeCortaRespostaLonga(t *testing.T) {
	_, saida := executarComPrompt(t, "", strings.Repeat("é", 8000))
	if saida != strings.Repeat("é", 8000) {
		t.Errorf("8000 caracteres deveriam passar inteiros (veio %d)", utf8.RuneCountInString(saida))
	}

	_, saida = executarComPrompt(t, "", strings.Repeat("é", 8001))
	if !strings.HasPrefix(saida, strings.Repeat("é", 8000)) || strings.HasPrefix(saida, strings.Repeat("é", 8001)) {
		t.Errorf("corte errado: começa com %d 'é'", utf8.RuneCountInString(saida)-utf8.RuneCountInString(strings.TrimLeft(saida, "é")))
	}
	if !strings.Contains(saida, "[resposta do Claude Code cortada: 8001 caracteres]") {
		t.Errorf("sem a marca do corte: %q", saida[len(saida)-80:])
	}
	if !utf8.ValidString(saida) {
		t.Error("o corte partiu um caractere no meio")
	}
}

// Spec 2026-10-15, D24.
func TestClaudeCodeLevaAsListasDeComandos(t *testing.T) {
	var recebidos []string
	c := &ClaudeCode{
		Diretorio:  "/padrao",
		Permitidos: []string{"node", "git status"},
		Negados:    []string{"rm"},
		Executor: func(_ context.Context, _ string, args []string) ([]byte, error) {
			recebidos = args
			return []byte(`{"result":"ok","is_error":false}`), nil
		},
	}
	if _, err := c.Executar(context.Background(), map[string]any{"instrucao": "x"}); err != nil {
		t.Fatal(err)
	}
	valor := func(flag string) string {
		i := slices.Index(recebidos, flag)
		if i < 0 || i+1 >= len(recebidos) {
			return ""
		}
		return recebidos[i+1]
	}
	if v := valor("--allowedTools"); v != "Bash(node:*),Bash(git status:*)" {
		t.Errorf("--allowedTools = %q", v)
	}
	if v := valor("--disallowedTools"); v != "Bash(rm:*)" {
		t.Errorf("--disallowedTools = %q", v)
	}

	c.Permitidos, c.Negados = nil, nil
	if _, err := c.Executar(context.Background(), map[string]any{"instrucao": "x"}); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(recebidos, "--allowedTools") || slices.Contains(recebidos, "--disallowedTools") {
		t.Errorf("lista vazia não deveria levar a flag: %v", recebidos)
	}
}
