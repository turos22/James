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
