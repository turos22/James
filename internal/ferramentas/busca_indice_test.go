package ferramentas

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Spec 2026-10-15 memória e disco, D11 e D12: buscar por nome usa o índice; a
// varredura fica de reserva.

func tresNotas(t *testing.T) (raiz string, a, b, c string) {
	t.Helper()
	raiz = t.TempDir()
	a, b, c = filepath.Join(raiz, "nota-a.txt"), filepath.Join(raiz, "nota-b.txt"), filepath.Join(raiz, "nota-c.txt")
	for _, p := range []string{a, b, c} {
		if err := os.WriteFile(p, []byte("tesouro\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return
}

func TestBuscarPorNomeUsaOIndiceENaoVarre(t *testing.T) {
	raiz, a, b, c := tresNotas(t)
	indiceFalso(t, []string{a, b}, nil) // o índice "não sabe" do c

	saida, err := buscarArquivos(raiz, opcoesBusca{Nome: "nota"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(saida, a) || !strings.Contains(saida, b) {
		t.Errorf("faltou resultado do índice:\n%s", saida)
	}
	if strings.Contains(saida, c) {
		t.Errorf("a varredura rodou mesmo com o índice respondendo:\n%s", saida)
	}
}

func TestBuscarPorNomeVarreQuandoOIndiceNaoAchaNada(t *testing.T) {
	raiz, a, _, _ := tresNotas(t)
	indiceFalso(t, []string{"/em/outro/lugar/nota.txt"}, nil)

	saida, err := buscarArquivos(raiz, opcoesBusca{Nome: "nota-a"})
	if err != nil || !strings.Contains(saida, a) {
		t.Errorf("saida=%q err=%v; queria a varredura achando %s", saida, err, a)
	}
}

func TestBuscarPorNomeVarreQuandoOIndiceFalha(t *testing.T) {
	raiz, a, _, _ := tresNotas(t)
	indiceFalso(t, nil, errors.New("sem plocate"))

	saida, err := buscarArquivos(raiz, opcoesBusca{Nome: "nota-a"})
	if err != nil || !strings.Contains(saida, a) {
		t.Errorf("saida=%q err=%v", saida, err)
	}
}

func TestBuscarPorConteudoNuncaUsaOIndice(t *testing.T) {
	raiz, _, _, _ := tresNotas(t)
	for _, o := range []opcoesBusca{{Conteudo: "tesouro"}, {Nome: "nota", Conteudo: "tesouro"}} {
		chamadas := indiceFalso(t, nil, nil)
		if _, err := buscarArquivos(raiz, o); err != nil {
			t.Fatal(err)
		}
		if *chamadas != 0 {
			t.Errorf("%+v chamou o índice %d vezes", o, *chamadas)
		}
	}
}

func TestBuscarPeloIndiceMarcaOCorteIgualAVarredura(t *testing.T) {
	raiz := t.TempDir()
	var caminhos []string
	for i := 0; i < 120; i++ {
		c := filepath.Join(raiz, fmt.Sprintf("nota-%03d.txt", i))
		if err := os.WriteFile(c, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		caminhos = append(caminhos, c)
	}
	indiceFalso(t, caminhos, nil)
	saida, _ := buscarArquivos(raiz, opcoesBusca{Nome: "nota"})
	if !strings.Contains(saida, "[busca cortada em 100 resultados: refine o pedido]") {
		t.Errorf("sem a marca de corte:\n%s", saida[len(saida)-200:])
	}
}

// Spec 2026-10-15, D26: o modelo ignorou a regra do prompt e não guardou onde
// achou o .env; o lembrete vem no próprio resultado da busca.
func TestBuscarComResultadoLembraDeGuardarOLugar(t *testing.T) {
	raiz, a, _, _ := tresNotas(t)
	indiceFalso(t, []string{a}, nil)
	f := NovoArquivos(nil)

	saida, err := f.Executar(context.Background(), map[string]any{"acao": "buscar", "caminho": raiz, "nome": "nota-a"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(saida, LembreteDeLugares) || !strings.Contains(LembreteDeLugares, "lugares") {
		t.Errorf("sem o lembrete no fim:\n%s", saida)
	}

	saida, _ = f.Executar(context.Background(), map[string]any{"acao": "buscar", "caminho": raiz, "nome": "nao-existe-nada"})
	if strings.Contains(saida, LembreteDeLugares) {
		t.Errorf("busca vazia não tem o que guardar:\n%s", saida)
	}
	saida, _ = f.Executar(context.Background(), map[string]any{"acao": "listar", "caminho": raiz})
	if strings.Contains(saida, LembreteDeLugares) {
		t.Errorf("o lembrete é só da busca:\n%s", saida)
	}
}
