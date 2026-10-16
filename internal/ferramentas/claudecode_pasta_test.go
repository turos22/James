package ferramentas

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Spec 2026-10-15 memória e disco, D16: pasta por pedido.

func claudeCodeQueGuardaAPasta(padrao string, recebida *string, chamadas *int) *ClaudeCode {
	return &ClaudeCode{
		Diretorio: padrao,
		Executor: func(_ context.Context, dir string, _ []string) ([]byte, error) {
			*recebida = dir
			*chamadas++
			return []byte(`{"result":"ok","is_error":false}`), nil
		},
	}
}

func TestClaudeCodeSemPastaUsaAPadrao(t *testing.T) {
	var dir string
	n := 0
	c := claudeCodeQueGuardaAPasta("/padrao/do/config", &dir, &n)
	if _, err := c.Executar(context.Background(), map[string]any{"instrucao": "faz X"}); err != nil {
		t.Fatal(err)
	}
	if dir != "/padrao/do/config" {
		t.Errorf("pasta = %q", dir)
	}
}

func TestClaudeCodeUsaAPastaPedida(t *testing.T) {
	projeto := t.TempDir()
	home, _ := os.UserHomeDir()
	naHome, err := os.MkdirTemp(home, ".james-teste-pasta-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(naHome) })

	for pedida, quer := range map[string]string{
		projeto:                      projeto,
		"~/" + filepath.Base(naHome): naHome,
		projeto + "/":                projeto,
		"  " + projeto + "  ":        projeto,
	} {
		var dir string
		n := 0
		c := claudeCodeQueGuardaAPasta("/padrao", &dir, &n)
		args := map[string]any{"instrucao": "faz X", "pasta": pedida}
		if !c.ConfirmacaoNecessaria(args) {
			t.Errorf("pasta válida %q não pediu aprovação", pedida)
		}
		if _, err := c.Executar(context.Background(), args); err != nil {
			t.Errorf("pasta %q: %v", pedida, err)
			continue
		}
		if dir != quer {
			t.Errorf("pasta %q → %q, queria %q", pedida, dir, quer)
		}
	}
}

func TestClaudeCodeRecusaPastaInvalidaSemCartaoESemRodar(t *testing.T) {
	arquivo := filepath.Join(t.TempDir(), "um-arquivo.txt")
	if err := os.WriteFile(arquivo, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()

	for _, pedida := range []string{"projeto/relativo", filepath.Join(t.TempDir(), "nao-existe"), arquivo, "/", home, "~", "/etc", "/usr"} {
		var dir string
		n := 0
		c := claudeCodeQueGuardaAPasta("/padrao", &dir, &n)
		args := map[string]any{"instrucao": "faz X", "pasta": pedida}
		if c.ConfirmacaoNecessaria(args) {
			t.Errorf("pasta inválida %q pediu aprovação: não há nada a aprovar", pedida)
		}
		if _, err := c.Executar(context.Background(), args); err == nil {
			t.Errorf("pasta inválida %q rodou sem erro", pedida)
		}
		if n != 0 {
			t.Errorf("pasta inválida %q chamou o Claude Code", pedida)
		}
	}
}

func TestClaudeCodeDescreveOPedidoNoCartao(t *testing.T) {
	projeto := t.TempDir()
	c := &ClaudeCode{Diretorio: "/padrao"}
	var _ DescreveConfirmacao = c

	d := c.DescricaoDaConfirmacao(map[string]any{"instrucao": "corrige o teste", "pasta": projeto})
	if d != "pedir ao Claude Code, em "+projeto+": corrige o teste" {
		t.Errorf("descrição = %q", d)
	}
	if d := c.DescricaoDaConfirmacao(map[string]any{"instrucao": "x"}); d != "pedir ao Claude Code, em /padrao: x" {
		t.Errorf("sem pasta: %q", d)
	}
	longa := strings.Repeat("a", 400)
	d = c.DescricaoDaConfirmacao(map[string]any{"instrucao": longa})
	if !strings.HasSuffix(d, strings.Repeat("a", 300)+"…") || strings.Contains(d, strings.Repeat("a", 301)) {
		t.Errorf("instrução longa não foi cortada em 300: %d caracteres", len(d))
	}
	if d := c.DescricaoDaConfirmacao(map[string]any{"instrucao": strings.Repeat("b", 300)}); strings.HasSuffix(d, "…") {
		t.Error("instrução de exatamente 300 caracteres foi cortada")
	}
	if d := c.DescricaoDaConfirmacao(map[string]any{"instrucao": strings.Repeat("b", 301)}); !strings.HasSuffix(d, strings.Repeat("b", 300)+"…") {
		t.Errorf("instrução de 301 caracteres não foi cortada: %q", d[len(d)-10:])
	}
	if d := c.DescricaoDaConfirmacao(map[string]any{"instrucao": "x", "pasta": "relativa"}); d != "" {
		t.Errorf("pasta inválida deveria não descrever: %q", d)
	}
}

func TestClaudeCodeDeclaraAPasta(t *testing.T) {
	d := NovoClaudeCode().Declaracao()
	p, ok := d.Parametros["pasta"]
	if !ok || !strings.Contains(p.Descricao, "~") {
		t.Errorf("parâmetro pasta = %+v, %v", p, ok)
	}
	for _, o := range d.Obrigatorios {
		if o == "pasta" {
			t.Error("pasta não pode ser obrigatória")
		}
	}
}
