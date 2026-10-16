package ferramentas_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"james/internal/ferramentas"
	"james/internal/memoria"
)

// Spec 2026-10-15 memória e disco, D2 a D8: a memória corrige em vez de só
// acumular.

type memoriaDeTeste struct {
	raiz string
	f    *ferramentas.SalvarNaMemoria
}

func novaMemoriaDeTeste(t *testing.T, notas map[string]string) memoriaDeTeste {
	t.Helper()
	raiz := filepath.Join(t.TempDir(), "Memoria")
	if err := os.MkdirAll(raiz, 0o755); err != nil {
		t.Fatal(err)
	}
	for assunto, conteudo := range notas {
		if err := os.WriteFile(filepath.Join(raiz, assunto+".md"), []byte(conteudo), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return memoriaDeTeste{raiz: raiz, f: ferramentas.NovoSalvarNaMemoria(memoria.NovoVault(raiz, 2000))}
}

func (m memoriaDeTeste) executar(args map[string]any) (string, error) {
	return m.f.Executar(context.Background(), args)
}

func (m memoriaDeTeste) nota(t *testing.T, assunto string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(m.raiz, assunto+".md"))
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSalvarSemAcaoContinuaAcrescentando(t *testing.T) {
	m := novaMemoriaDeTeste(t, map[string]string{"carro": "- C3.\n"})
	if _, err := m.executar(map[string]any{"assunto": "carro", "texto": "Tem moto também."}); err != nil {
		t.Fatal(err)
	}
	if got := m.nota(t, "carro"); got != "- C3.\n- Tem moto também.\n" {
		t.Errorf("nota = %q", got)
	}
}

func TestAcrescentarRepetidoDizQueJaEstava(t *testing.T) {
	m := novaMemoriaDeTeste(t, map[string]string{"carro": "- C3.\n"})
	saida, err := m.executar(map[string]any{"acao": "acrescentar", "assunto": "carro", "texto": "c3."})
	if err != nil {
		t.Fatalf("repetido virou erro: %v", err)
	}
	if !strings.Contains(saida, "Já estava na memória") || !strings.Contains(saida, "carro") {
		t.Errorf("saída = %q", saida)
	}
	if got := m.nota(t, "carro"); got != "- C3.\n" {
		t.Errorf("nota mudou: %q", got)
	}
}

func TestSubstituirTrocaEDizOQueTrocou(t *testing.T) {
	m := novaMemoriaDeTeste(t, map[string]string{"carro": "- O carro do Arthur é um Fusca 1971 azul.\n"})
	saida, err := m.executar(map[string]any{
		"acao": "substituir", "assunto": "carro",
		"antigo": "O carro do Arthur é um Fusca 1971 azul.", "texto": "O carro do Arthur é um Citroen C3 2020.",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, trecho := range []string{"Troquei", "carro", "Fusca 1971", "Citroen C3 2020"} {
		if !strings.Contains(saida, trecho) {
			t.Errorf("saída %q não diz %q", saida, trecho)
		}
	}
	if got := m.nota(t, "carro"); got != "- O carro do Arthur é um Citroen C3 2020.\n" {
		t.Errorf("nota = %q", got)
	}
}

func TestSubstituirVariasDizQuantas(t *testing.T) {
	m := novaMemoriaDeTeste(t, map[string]string{"gosto": "- Marvel.\n- Pizza.\n- marvel.\n"})
	saida, err := m.executar(map[string]any{"acao": "substituir", "assunto": "gosto", "antigo": "Marvel.", "texto": "Marvel e Dragon Ball."})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(saida, "2 linhas") {
		t.Errorf("saída = %q, queria a contagem", saida)
	}
}

func TestRemoverTiraEDizOQueTirou(t *testing.T) {
	m := novaMemoriaDeTeste(t, map[string]string{"carro": "- Fusca.\n- C3.\n"})
	saida, err := m.executar(map[string]any{"acao": "remover", "assunto": "carro", "antigo": "Fusca."})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(saida, "Removi") || !strings.Contains(saida, "Fusca.") {
		t.Errorf("saída = %q", saida)
	}
	if got := m.nota(t, "carro"); got != "- C3.\n" {
		t.Errorf("nota = %q", got)
	}
}

func TestAcaoInvalidaOuSemParametroNaoEscreve(t *testing.T) {
	antes := "- C3.\n"
	for nome, args := range map[string]map[string]any{
		"acao desconhecida":     {"acao": "trocar", "assunto": "carro", "texto": "x"},
		"substituir sem antigo": {"acao": "substituir", "assunto": "carro", "texto": "x"},
		"substituir sem texto":  {"acao": "substituir", "assunto": "carro", "antigo": "C3."},
		"remover sem antigo":    {"acao": "remover", "assunto": "carro"},
		"remover sem assunto":   {"acao": "remover", "antigo": "C3."},
	} {
		m := novaMemoriaDeTeste(t, map[string]string{"carro": antes})
		if _, err := m.executar(args); err == nil {
			t.Errorf("%s: sem erro", nome)
		}
		if got := m.nota(t, "carro"); got != antes {
			t.Errorf("%s: a nota mudou: %q", nome, got)
		}
	}
}

func TestAntigoQueNaoExisteVoltaComAsLinhasAtuais(t *testing.T) {
	m := novaMemoriaDeTeste(t, map[string]string{"carro": "- C3.\n"})
	_, err := m.executar(map[string]any{"acao": "remover", "assunto": "carro", "antigo": "Fusca."})
	if err == nil || !strings.Contains(err.Error(), "- C3.") {
		t.Errorf("erro = %v, queria as linhas atuais para o modelo tentar de novo", err)
	}
}

func TestSubstituirTambemRecusaValorRevelado(t *testing.T) {
	m := novaMemoriaDeTeste(t, map[string]string{"projeto": "- usa uma chave.\n"})
	segredos := ferramentas.NovoSegredosLidos()
	segredos.Registrar([]string{"abcdef123456"})
	m.f.Segredos = segredos

	_, err := m.executar(map[string]any{"acao": "substituir", "assunto": "projeto", "antigo": "usa uma chave.", "texto": "a chave é abcdef123456"})
	if err == nil || strings.Contains(err.Error(), "abcdef123456") {
		t.Errorf("erro = %v, queria recusa sem repetir o valor", err)
	}
	if got := m.nota(t, "projeto"); got != "- usa uma chave.\n" {
		t.Errorf("a nota mudou: %q", got)
	}
}

func TestSubstituirTambemRecusaCredencial(t *testing.T) {
	m := novaMemoriaDeTeste(t, map[string]string{"projeto": "- usa uma chave.\n"})
	chave := "sk-" + "ant-" + "api03-" + "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789"

	_, err := m.executar(map[string]any{"acao": "substituir", "assunto": "projeto", "antigo": "usa uma chave.", "texto": "a chave é " + chave})
	if err == nil || strings.Contains(err.Error(), chave) {
		t.Errorf("erro = %v, queria recusa sem repetir a credencial", err)
	}
	if got := m.nota(t, "projeto"); got != "- usa uma chave.\n" {
		t.Errorf("a nota mudou: %q", got)
	}
}

func TestDeclaracaoTemAcaoEAntigo(t *testing.T) {
	m := novaMemoriaDeTeste(t, nil)
	d := m.f.Declaracao()
	for _, p := range []string{"acao", "assunto", "texto", "antigo"} {
		if _, ok := d.Parametros[p]; !ok {
			t.Errorf("falta o parâmetro %q", p)
		}
	}
	for _, trecho := range []string{"substituir", "remover", "diga ao Arthur"} {
		if !strings.Contains(d.Descricao, trecho) {
			t.Errorf("a descrição não diz %q:\n%s", trecho, d.Descricao)
		}
	}
	if len(d.Obrigatorios) != 1 || d.Obrigatorios[0] != "assunto" {
		t.Errorf("Obrigatorios = %v, queria só assunto (texto e antigo dependem da ação)", d.Obrigatorios)
	}
}
