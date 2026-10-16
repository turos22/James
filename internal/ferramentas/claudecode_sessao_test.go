package ferramentas

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"
)

// Spec 2026-10-15 memória e disco, D18: o Claude Code guarda a conversa por
// pasta; --resume de uma sessão criada em outra pasta não acha nada.

func TestIdDaSessaoPorPasta(t *testing.T) {
	a := idDaSessao("11111111-2222-3333-4444-555555555555", "/p/a")
	if _, err := uuid.Parse(a); err != nil {
		t.Fatalf("%q não é UUID: %v", a, err)
	}
	if a != idDaSessao("11111111-2222-3333-4444-555555555555", "/p/a") {
		t.Error("o id não é estável para o mesmo par")
	}
	if a == idDaSessao("11111111-2222-3333-4444-555555555555", "/p/b") {
		t.Error("outra pasta deu o mesmo id")
	}
	if a == idDaSessao("99999999-2222-3333-4444-555555555555", "/p/a") {
		t.Error("outra sessão deu o mesmo id")
	}
	// Separador entre os dois campos: ("s", "x/p") e ("sx", "/p") não colidem.
	if idDaSessao("s", "x/p") == idDaSessao("sx", "/p") {
		t.Error("concatenação ambígua")
	}
	if idDaSessao("", "/p/a") != "" {
		t.Error("sem sessão do James, sem sessão do Claude Code")
	}
}

func TestClaudeCodeRetomaSoNaMesmaPasta(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	var chamadas [][]string
	c := &ClaudeCode{
		Diretorio: "/padrao",
		Executor: func(_ context.Context, _ string, args []string) ([]byte, error) {
			chamadas = append(chamadas, args)
			return []byte(`{"result":"ok","is_error":false}`), nil
		},
	}
	ctx := sessaoDeTeste("11111111-2222-3333-4444-555555555555")
	for _, pasta := range []string{a, a, b} {
		if _, err := c.Executar(ctx, map[string]any{"instrucao": "x", "pasta": pasta}); err != nil {
			t.Fatal(err)
		}
	}
	idA := idDaSessao("11111111-2222-3333-4444-555555555555", a)
	idB := idDaSessao("11111111-2222-3333-4444-555555555555", b)
	confere := func(i int, flag, id string) {
		t.Helper()
		j := slices.Index(chamadas[i], flag)
		if j < 0 || j+1 >= len(chamadas[i]) || chamadas[i][j+1] != id {
			t.Errorf("chamada %d: queria %s %s, veio %v", i+1, flag, id, chamadas[i])
		}
	}
	confere(0, "--session-id", idA)
	confere(1, "--resume", idA)
	confere(2, "--session-id", idB)
}
