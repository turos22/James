package ferramentas

import (
	"context"
	"os"
	"os/exec"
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

// Spec 2026-10-15, D27: o CLI interativo de verdade no tmux, duas chamadas na
// mesma pasta, a segunda reaproveitando a sessão aberta. A tela de confiança
// da pasta temporária é respondida por este TESTE (o James nunca responde).
func TestClaudeCodeInterativoDeVerdade(t *testing.T) {
	if os.Getenv("JAMES_TESTE_CLAUDE_CODE") != "1" {
		t.Skip("defina JAMES_TESTE_CLAUDE_CODE=1 para rodar com o Claude Code real")
	}
	in := NovoInterativo(t.TempDir(), []string{"true"}, exec.LookPath)
	if in == nil {
		t.Skip("sem tmux")
	}
	in.abrir = func([]string) (func() bool, error) { return func() bool { return true }, nil }
	pasta := t.TempDir()
	nome := nomeDaSessaoTmux(pasta, "consulta")
	t.Cleanup(func() { _, _ = rodarTmux(context.Background(), "kill-session", "-t", nome) })

	pronto := make(chan struct{})
	go func() {
		for i := 0; i < 100; i++ {
			select {
			case <-pronto:
				return
			case <-time.After(300 * time.Millisecond):
			}
			tela, _ := rodarTmux(context.Background(), "capture-pane", "-p", "-t", nome)
			if telaPedeConfianca(string(tela)) {
				// Repete: logo que a tela aparece o CLI ainda não aceita teclas.
				time.Sleep(time.Second)
				_, errTecla := rodarTmux(context.Background(), "send-keys", "-t", nome, "Down", "Enter")
				t.Logf("ajuda: mandei Down Enter (err=%v)", errTecla)
			} else if telaPronta(string(tela)) {
				return
			}
		}
	}()
	defer close(pronto)

	prompt, _ := os.ReadFile("../../prompts/claude_code.md")
	c := NovoClaudeCode()
	c.Timeout = 90 * time.Second
	c.Prompt = strings.TrimSpace(string(prompt))
	c.Permitidos = []string{"node"}
	c.Negados = []string{"rm"}
	c.Interativo = in
	ctx := ComSessao(context.Background(), "interativo-"+filepath.Base(pasta))

	for i, instr := range []string{
		"Crie conta.js que imprime 2+3, rode com node conta.js e diga o resultado.",
		"Agora mude conta.js para imprimir 10*10,\nrode de novo e diga o resultado.",
	} {
		inicio := time.Now()
		saida, err := c.Executar(ctx, map[string]any{"instrucao": instr, "pasta": pasta})
		t.Logf("chamada %d (%.1fs): err=%v\n%s", i+1, time.Since(inicio).Seconds(), err, saida)
		if err != nil {
			t.Fatal(err)
		}
	}
	out, _ := rodarTmux(context.Background(), "list-sessions")
	if n := strings.Count(string(out), nome); n != 1 {
		t.Errorf("sessões %s no tmux: %d, queria 1 (reaproveitada)", nome, n)
	}
	tela, _ := rodarTmux(context.Background(), "capture-pane", "-p", "-t", nome)
	t.Logf("TELA DO CLI:\n%s", tela)
}
