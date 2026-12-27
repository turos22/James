package ferramentas

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// Spec 2026-10-15, D29 a D34: modo trabalho (criar ou melhorar código, sem
// pedir permissões, /modo-trabalho) e modo consulta (dúvida, achar problema).

func TestClaudeCodeDeclaraOModo(t *testing.T) {
	p, ok := NovoClaudeCode().Declaracao().Parametros["modo"]
	if !ok || !strings.Contains(p.Descricao, "trabalho") || !strings.Contains(p.Descricao, "consulta") {
		t.Errorf("parâmetro modo = %+v, %v", p, ok)
	}
}

func TestModoDoPedido(t *testing.T) {
	for entrada, quer := range map[any]string{nil: "consulta", "": "consulta", "consulta": "consulta", "trabalho": "trabalho"} {
		args := map[string]any{}
		if entrada != nil {
			args["modo"] = entrada
		}
		if got, err := modoDoPedido(args); err != nil || got != quer {
			t.Errorf("modo %v → %q, %v; queria %q", entrada, got, err, quer)
		}
	}
	if _, err := modoDoPedido(map[string]any{"modo": "turbo"}); err == nil {
		t.Error("modo desconhecido deveria ser erro")
	}
}

func TestModoInvalidoNaoPedeCartaoNemRoda(t *testing.T) {
	rodou := 0
	c := &ClaudeCode{Diretorio: t.TempDir(), Executor: func(context.Context, string, []string) ([]byte, error) {
		rodou++
		return []byte(`{"result":"ok"}`), nil
	}}
	args := map[string]any{"instrucao": "x", "modo": "turbo"}
	if c.ConfirmacaoNecessaria(args) {
		t.Error("modo inválido pediu aprovação")
	}
	if _, err := c.Executar(context.Background(), args); err == nil || rodou != 0 {
		t.Errorf("err=%v rodou=%d", err, rodou)
	}
}

func TestCartaoDizOModoTrabalho(t *testing.T) {
	c := &ClaudeCode{Diretorio: "/padrao"}
	d := c.DescricaoDaConfirmacao(map[string]any{"instrucao": "cria um app", "modo": "trabalho"})
	if !strings.Contains(d, "modo trabalho") || !strings.Contains(d, "sem pedir permissões") || !strings.Contains(d, "cria um app") {
		t.Errorf("cartão do trabalho = %q", d)
	}
	if d := c.DescricaoDaConfirmacao(map[string]any{"instrucao": "x"}); d != "pedir ao Claude Code, em /padrao: x" {
		t.Errorf("cartão da consulta mudou: %q", d)
	}
}

func TestArgsDoInterativoPorModo(t *testing.T) {
	c := &ClaudeCode{Prompt: "p", Permitidos: []string{"node"}, Negados: []string{"rm"}}

	trabalho := c.argsDoInterativo("trabalho", "id", false)
	if !slices.Contains(trabalho, "--dangerously-skip-permissions") {
		t.Errorf("trabalho sem pular permissões: %v", trabalho)
	}
	if i := slices.Index(trabalho, "--disallowedTools"); i < 0 || trabalho[i+1] != "Bash(rm:*)" {
		t.Errorf("trabalho sem os negados: %v", trabalho)
	}
	if slices.Contains(trabalho, "--permission-mode") || slices.Contains(trabalho, "--allowedTools") {
		t.Errorf("trabalho com permissões que não fazem sentido sem perguntas: %v", trabalho)
	}

	consulta := c.argsDoInterativo("consulta", "id", false)
	if slices.Contains(consulta, "--dangerously-skip-permissions") {
		t.Errorf("consulta pulando permissões: %v", consulta)
	}
	if i := slices.Index(consulta, "--permission-mode"); i < 0 || consulta[i+1] != "acceptEdits" {
		t.Errorf("consulta sem acceptEdits: %v", consulta)
	}

	for _, args := range [][]string{trabalho, consulta, MontarArgs("x", "", false)} {
		if slices.Contains(args, "--setting-sources") {
			t.Errorf("a configuração do Arthur (skills) tem que valer: %v", args)
		}
	}
}

func TestSessoesSeparadasPorModo(t *testing.T) {
	if nomeDaSessaoTmux("/p", "trabalho") == nomeDaSessaoTmux("/p", "consulta") {
		t.Error("mesma sessão do tmux para os dois modos: as opções de subida são diferentes")
	}
	if idDaSessaoNoModo("s", "/p", "trabalho") == idDaSessaoNoModo("s", "/p", "consulta") {
		t.Error("mesma conversa para os dois modos")
	}
	if idDaSessaoNoModo("s", "/p", "consulta") != idDaSessao("s", "/p") {
		t.Error("a consulta mudou de id: as conversas de antes não seriam retomadas")
	}
}

func TestTrabalhoComecaComModoTrabalhoSoNaPrimeira(t *testing.T) {
	f := &tmuxFalso{vivas: map[string]bool{}, tela: "❯ \n ⏵⏵ bypass permissions on", resposta: "[SPEC PRONTA: docs/spec.md]"}
	in, _ := interativoDeTeste(t, f)
	c := &ClaudeCode{Diretorio: t.TempDir(), Interativo: in}
	ctx := ComSessao(context.Background(), "s1")

	if _, err := c.Executar(ctx, map[string]any{"instrucao": "cria um app de tarefas", "modo": "trabalho"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Executar(ctx, map[string]any{"instrucao": "aprovado", "modo": "trabalho"}); err != nil {
		t.Fatal(err)
	}
	if len(f.colado) != 2 || !strings.HasPrefix(f.colado[0], "/modo-trabalho ") || !strings.Contains(f.colado[0], "cria um app de tarefas") {
		t.Fatalf("colado = %q", f.colado)
	}
	if f.colado[1] != "aprovado" {
		t.Errorf("a 2ª mensagem tem que ir crua (o modo vale para a sessão): %q", f.colado[1])
	}
	var subiu []string
	for _, cmd := range f.comandos {
		if cmd[0] == "new-session" {
			subiu = cmd
		}
	}
	if !slices.Contains(subiu, "--dangerously-skip-permissions") {
		t.Errorf("new-session do trabalho = %v", subiu)
	}
}

func TestTrabalhoSemJanelaRecusa(t *testing.T) {
	rodou := 0
	c := &ClaudeCode{Diretorio: t.TempDir(), Executor: func(context.Context, string, []string) ([]byte, error) {
		rodou++
		return []byte(`{"result":"ok"}`), nil
	}}
	_, err := c.Executar(context.Background(), map[string]any{"instrucao": "cria um app", "modo": "trabalho"})
	if err == nil || !strings.Contains(err.Error(), "janela") || rodou != 0 {
		t.Errorf("err=%v rodou=%d: o modo trabalho precisa da janela", err, rodou)
	}
}

func TestAvisoDoModoSemPermissoesFicaComOArthur(t *testing.T) {
	aviso := "WARNING: Claude Code running in Bypass Permissions mode\n ❯ No, exit\n   Yes, I accept"
	if telaPronta(aviso) || !telaPedeAceite(aviso) {
		t.Error("o aviso do modo sem permissões tem que esperar o Arthur")
	}
	if !telaPronta("❯ \n ⏵⏵ bypass permissions on (shift+tab to cycle)") {
		t.Error("a linha de modo do bypass também é tela pronta")
	}

	f := &tmuxFalso{vivas: map[string]bool{}, tela: aviso, semStop: true}
	in, _ := interativoDeTeste(t, f)
	ctx, cancelar := context.WithTimeout(context.Background(), 50e6)
	defer cancelar()
	_, err := in.Perguntar(ctx, &ClaudeCode{}, "/p/x", "trabalho", "id", "x")
	if err == nil || !strings.Contains(err.Error(), "aviso") {
		t.Errorf("erro = %v", err)
	}
	for _, cmd := range f.comandos {
		if cmd[0] == "send-keys" || cmd[0] == "paste-buffer" {
			t.Errorf("o James respondeu o aviso por conta própria: %v", cmd)
		}
	}
}

func TestSemSessaoTrabalhoEConsultaNaoDividemConversa(t *testing.T) {
	f := &tmuxFalso{vivas: map[string]bool{}, tela: "❯ \n ⏵⏵ accept edits on", resposta: "ok"}
	in, _ := interativoDeTeste(t, f)
	c := &ClaudeCode{Diretorio: t.TempDir(), Interativo: in}
	for _, modo := range []string{"trabalho", "consulta"} {
		f.tela = map[string]string{"trabalho": "❯ \n ⏵⏵ bypass permissions on", "consulta": "❯ \n ⏵⏵ accept edits on"}[modo]
		if _, err := c.Executar(context.Background(), map[string]any{"instrucao": "x", "modo": modo}); err != nil {
			t.Fatal(err)
		}
	}
	var ids []string
	for _, cmd := range f.comandos {
		if cmd[0] == "new-session" {
			i := slices.Index(cmd, "--session-id")
			if i < 0 {
				i = slices.Index(cmd, "--resume")
			}
			ids = append(ids, cmd[i+1])
		}
	}
	if len(ids) != 2 || ids[0] == ids[1] || ids[0] == "" {
		t.Errorf("ids = %q: sem sessão do James, os dois modos ainda precisam de conversas separadas", ids)
	}
}
