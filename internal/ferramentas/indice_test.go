package ferramentas

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Spec 2026-10-15 memória e disco, D11 a D13: busca por nome pelo índice do
// sistema (plocate), com as mesmas regras da varredura.

func arvoreDeTeste(t *testing.T) string {
	t.Helper()
	raiz := t.TempDir()
	for _, p := range []string{
		"proj/notas.txt", "proj/sub/notas-velhas.txt", "proj/.oculta/notas.txt",
		"proj/node_modules/x/notas.txt", "proj/a/b/c/d/e/f/g/h/notas.txt",
		"proj2/notas.txt",
	} {
		caminho := filepath.Join(raiz, p)
		if err := os.MkdirAll(filepath.Dir(caminho), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(caminho, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(raiz, "proj", "notas-pasta"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(raiz, "proj", "notas.txt"), filepath.Join(raiz, "proj", "notas-link")); err != nil {
		t.Fatal(err)
	}
	return raiz
}

func TestAceitarDoIndiceAplicaAsRegrasDaVarredura(t *testing.T) {
	raiz := arvoreDeTeste(t)
	proj := filepath.Join(raiz, "proj")
	o := opcoesBusca{Nome: "notas"}

	casos := map[string]string{
		filepath.Join(proj, "notas.txt"):                      "arquivo  " + filepath.Join(proj, "notas.txt"),
		filepath.Join(proj, "sub", "notas-velhas.txt"):        "arquivo  " + filepath.Join(proj, "sub", "notas-velhas.txt"),
		filepath.Join(proj, "notas-pasta"):                    "pasta    " + filepath.Join(proj, "notas-pasta") + "/",
		filepath.Join(raiz, "proj2", "notas.txt"):             "", // pasta-irmã com o mesmo prefixo
		filepath.Join(proj, ".oculta", "notas.txt"):           "", // oculto
		filepath.Join(proj, "node_modules", "x", "notas.txt"): "", // cache
		filepath.Join(proj, "a/b/c/d/e/f/g/h/notas.txt"):      "", // fundo demais (9 níveis)
		filepath.Join(proj, "apagado-notas.txt"):              "", // o índice cita, o disco não tem
		filepath.Join(proj, "notas-link"):                     "", // link: a varredura também pula
		proj:                                                  "", // a própria raiz
		"/etc/notas.txt":                                      "", // fora
		filepath.Join(proj, "sub", "outro.txt"):               "", // nome não casa
	}
	for caminho, quer := range casos {
		linha, ok := aceitarDoIndice(caminho, proj, o, true)
		if quer == "" && ok {
			t.Errorf("aceitou %s → %q", caminho, linha)
		}
		if quer != "" && (!ok || linha != quer) {
			t.Errorf("aceitarDoIndice(%s) = %q, %v; queria %q", caminho, linha, ok, quer)
		}
	}
}

func TestAceitarDoIndiceComOcultosECacheLiberados(t *testing.T) {
	raiz := arvoreDeTeste(t)
	proj := filepath.Join(raiz, "proj")
	oculto := filepath.Join(proj, ".oculta", "notas.txt")
	if _, ok := aceitarDoIndice(oculto, proj, opcoesBusca{Nome: "notas", IncluirOcultos: true}, true); !ok {
		t.Error("com incluir_ocultos o arquivo oculto deveria entrar")
	}
	// A pasta-irmã vira "../proj2/..." no Rel: não pode depender da regra de
	// ocultos para ficar de fora.
	irma := filepath.Join(raiz, "proj2", "notas.txt")
	if _, ok := aceitarDoIndice(irma, proj, opcoesBusca{Nome: "notas", IncluirOcultos: true}, true); ok {
		t.Error("a pasta-irmã com o mesmo prefixo entrou com incluir_ocultos")
	}
	cache := filepath.Join(proj, "node_modules", "x", "notas.txt")
	if _, ok := aceitarDoIndice(cache, proj, opcoesBusca{Nome: "notas"}, false); !ok {
		t.Error("com a raiz dentro de cache (pularCache=false) o arquivo deveria entrar")
	}
}

func TestAceitarDoIndiceComGlob(t *testing.T) {
	raiz := arvoreDeTeste(t)
	proj := filepath.Join(raiz, "proj")
	if _, ok := aceitarDoIndice(filepath.Join(proj, "notas.txt"), proj, opcoesBusca{Nome: "*.TXT"}, true); !ok {
		t.Error("glob sem caixa deveria casar")
	}
	if _, ok := aceitarDoIndice(filepath.Join(proj, "notas.txt"), proj, opcoesBusca{Nome: "*.md"}, true); ok {
		t.Error("glob que não casa entrou")
	}
}

func TestComandoDoIndicePoeOSeparadorAntesDoNome(t *testing.T) {
	got := comandoDoIndice("-x")
	quer := []string{"plocate", "-0", "-i", "-b", "--", "-x"}
	if !reflect.DeepEqual(got, quer) {
		t.Errorf("comandoDoIndice = %v, queria %v", got, quer)
	}
}

func TestDividirPorNUL(t *testing.T) {
	s := bufio.NewScanner(strings.NewReader("/a/b\x00/c d/e\x00/f\ng\x00"))
	s.Split(dividirPorNUL)
	var got []string
	for s.Scan() {
		got = append(got, s.Text())
	}
	if quer := []string{"/a/b", "/c d/e", "/f\ng"}; !reflect.DeepEqual(got, quer) {
		t.Errorf("got %q, queria %q", got, quer)
	}
}

// indiceFalso troca o executor do índice e devolve os caminhos dados, parando
// quando o filtro pede.
func indiceFalso(t *testing.T, caminhos []string, erro error) *int {
	t.Helper()
	chamadas := 0
	antes := rodarIndice
	rodarIndice = func(_ context.Context, _ []string, cada func(string) bool) error {
		chamadas++
		for _, c := range caminhos {
			if !cada(c) {
				return nil
			}
		}
		return erro
	}
	t.Cleanup(func() { rodarIndice = antes })
	return &chamadas
}

func TestBuscarPeloIndiceParaEmCem(t *testing.T) {
	raiz := t.TempDir()
	var caminhos []string
	for i := 0; i < 150; i++ {
		c := filepath.Join(raiz, fmt.Sprintf("nota-%03d.txt", i))
		if err := os.WriteFile(c, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		caminhos = append(caminhos, c)
	}
	indiceFalso(t, caminhos, nil)

	linhas, cortou, err := buscarPeloIndice(context.Background(), raiz, opcoesBusca{Nome: "nota"})
	if err != nil || !cortou || len(linhas) != maxResultadosDaBusca {
		t.Errorf("linhas=%d cortou=%v err=%v; queria %d, true, nil", len(linhas), cortou, err, maxResultadosDaBusca)
	}
}

func TestBuscarPeloIndiceDevolveOErroDoIndice(t *testing.T) {
	indiceFalso(t, nil, errors.New("plocate: não achei o banco"))
	if _, _, err := buscarPeloIndice(context.Background(), t.TempDir(), opcoesBusca{Nome: "x"}); err == nil {
		t.Error("o erro do índice sumiu: a busca não cairia na varredura")
	}
}
