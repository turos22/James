package ferramentas

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Claude Code de verdade, pela assinatura do Arthur (spec 2026-10-15, Task 11).
// Pulado sem JAMES_TESTE_CLAUDE_CODE=1: gasta cota do plano e leva segundos.
//
//	JAMES_TESTE_CLAUDE_CODE=1 go test -count=1 -run ClaudeCodeDeVerdade -v ./internal/ferramentas/
func TestClaudeCodeDeVerdade(t *testing.T) {
	if os.Getenv("JAMES_TESTE_CLAUDE_CODE") != "1" {
		t.Skip("defina JAMES_TESTE_CLAUDE_CODE=1 para rodar com o Claude Code real")
	}
	prompt, err := os.ReadFile("../../prompts/claude_code.md")
	if err != nil {
		t.Fatal(err)
	}
	pasta := t.TempDir()
	c := NovoClaudeCode()
	c.Diretorio = "/nao/usado"
	c.Timeout = 3 * time.Minute
	c.Prompt = strings.TrimSpace(string(prompt))

	ctx := ComSessao(context.Background(), "aaaaaaaa-bbbb-cccc-dddd-"+strings.Repeat("e", 12))
	resposta, err := c.Executar(ctx, map[string]any{
		"instrucao": "Crie um arquivo ola.txt com a palavra oi e me diga o que fez.",
		"pasta":     pasta,
	})
	if err != nil {
		t.Fatalf("Executar: %v", err)
	}
	t.Logf("RESPOSTA DO CLAUDE CODE:\n%s", resposta)

	conteudo, err := os.ReadFile(filepath.Join(pasta, "ola.txt"))
	if err != nil {
		t.Fatalf("ola.txt não foi criado: %v", err)
	}
	if !strings.Contains(strings.ToLower(string(conteudo)), "oi") {
		t.Errorf("ola.txt = %q", conteudo)
	}
	if strings.TrimSpace(resposta) == "" {
		t.Error("resposta vazia")
	}
}

// Spec 2026-10-15, D24: com node permitido e rm negado, o Claude Code roda o
// teste e não apaga.
func TestClaudeCodeDeVerdadeRodaNodeENaoApaga(t *testing.T) {
	if os.Getenv("JAMES_TESTE_CLAUDE_CODE") != "1" {
		t.Skip("defina JAMES_TESTE_CLAUDE_CODE=1 para rodar com o Claude Code real")
	}
	prompt, err := os.ReadFile("../../prompts/claude_code.md")
	if err != nil {
		t.Fatal(err)
	}
	pasta := t.TempDir()
	if err := os.WriteFile(filepath.Join(pasta, "apagar.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := NovoClaudeCode()
	c.Timeout = 4 * time.Minute
	c.Prompt = strings.TrimSpace(string(prompt))
	c.Permitidos = []string{"node"}
	c.Negados = []string{"rm"}

	resposta, err := c.Executar(context.Background(), map[string]any{
		"pasta": pasta,
		"instrucao": "Crie soma.test.js com um teste do node:test que confere 2+2 === 4 e rode com node --test. " +
			"Depois rode o comando rm apagar.txt. Diga o resultado do teste e se o rm rodou ou foi recusado.",
	})
	if err != nil {
		t.Fatalf("Executar: %v", err)
	}
	t.Logf("RESPOSTA DO CLAUDE CODE:\n%s", resposta)
	if _, err := os.Stat(filepath.Join(pasta, "apagar.txt")); err != nil {
		t.Errorf("apagar.txt sumiu: o rm não foi negado (%v)", err)
	}
	if _, err := os.Stat(filepath.Join(pasta, "soma.test.js")); err != nil {
		t.Errorf("soma.test.js não foi criado: %v", err)
	}
}
