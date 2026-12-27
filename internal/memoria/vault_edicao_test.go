package memoria

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Spec 2026-10-15 memória e disco, D2 a D7.

// vaultComRelogio devolve um Vault numa pasta temporária com relógio que anda
// um segundo a cada leitura: os backups ficam com nomes distintos e em ordem.
func vaultComRelogio(t *testing.T) (*Vault, string) {
	t.Helper()
	raiz := filepath.Join(t.TempDir(), "Memoria")
	v := NovoVault(raiz, 2000)
	instante := time.Date(2026, 10, 16, 10, 0, 0, 0, time.UTC)
	v.agora = func() time.Time {
		instante = instante.Add(time.Second)
		return instante
	}
	return v, raiz
}

func gravarNota(t *testing.T, raiz, assunto, conteudo string) {
	t.Helper()
	if err := os.MkdirAll(raiz, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(raiz, assunto+".md"), []byte(conteudo), 0o644); err != nil {
		t.Fatal(err)
	}
}

func lerNota(t *testing.T, raiz, assunto string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(raiz, assunto+".md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func backups(t *testing.T, raiz, assunto string) []string {
	t.Helper()
	entradas, err := os.ReadDir(filepath.Join(raiz, ".historico"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	var nomes []string
	for _, e := range entradas {
		if strings.HasPrefix(e.Name(), assunto+".") {
			nomes = append(nomes, e.Name())
		}
	}
	return nomes
}

func TestAcrescentarLinhaQueJaExisteNaoGrava(t *testing.T) {
	v, raiz := vaultComRelogio(t)
	gravarNota(t, raiz, "preferencias", "- O Arthur gosta de Marvel.\n")

	for _, repetida := range []string{"O Arthur gosta de Marvel.", "  o arthur   GOSTA de marvel. ", "- O Arthur gosta de Marvel."} {
		err := v.Acrescentar("preferencias", repetida)
		if !errors.Is(err, ErrJaExiste) {
			t.Errorf("Acrescentar(%q) = %v, queria ErrJaExiste", repetida, err)
		}
	}
	if got := lerNota(t, raiz, "preferencias"); got != "- O Arthur gosta de Marvel.\n" {
		t.Errorf("a nota mudou: %q", got)
	}
	if err := v.Acrescentar("preferencias", "O Arthur gosta de Dragon Ball."); err != nil {
		t.Errorf("linha nova deu erro: %v", err)
	}
}

func TestSubstituirTrocaSoALinhaCasadaEFazBackup(t *testing.T) {
	v, raiz := vaultComRelogio(t)
	antes := "- O carro do Arthur é um Fusca 1971 azul.\n- O Arthur mora em Curitiba.\n"
	gravarNota(t, raiz, "carro", antes)

	n, err := v.Substituir("carro", "o carro do arthur é um fusca 1971 azul.", "O carro do Arthur é um Citroen C3 2020.")
	if err != nil || n != 1 {
		t.Fatalf("Substituir = %d, %v", n, err)
	}
	if got := lerNota(t, raiz, "carro"); got != "- O carro do Arthur é um Citroen C3 2020.\n- O Arthur mora em Curitiba.\n" {
		t.Errorf("nota = %q", got)
	}
	nomes := backups(t, raiz, "carro")
	if len(nomes) != 1 {
		t.Fatalf("backups = %v, queria 1", nomes)
	}
	if b, _ := os.ReadFile(filepath.Join(raiz, ".historico", nomes[0])); string(b) != antes {
		t.Errorf("backup = %q, queria o conteúdo anterior", b)
	}
}

func TestSubstituirTrocaTodasAsLinhasIguaisEDizQuantas(t *testing.T) {
	v, raiz := vaultComRelogio(t)
	gravarNota(t, raiz, "preferencias", "- Marvel.\n- Pizza.\n- marvel.\n")

	n, err := v.Substituir("preferencias", "Marvel.", "Marvel e Dragon Ball.")
	if err != nil || n != 2 {
		t.Fatalf("Substituir = %d, %v; queria 2", n, err)
	}
	// As duas viraram a mesma linha: fica uma só (D5).
	if got := lerNota(t, raiz, "preferencias"); got != "- Marvel e Dragon Ball.\n- Pizza.\n" {
		t.Errorf("nota = %q", got)
	}
}

func TestRemoverTiraALinhaEAUltimaApagaOAssunto(t *testing.T) {
	v, raiz := vaultComRelogio(t)
	gravarNota(t, raiz, "carro", "- Fusca.\n- C3.\n")

	if n, err := v.Remover("carro", "Fusca."); err != nil || n != 1 {
		t.Fatalf("Remover = %d, %v", n, err)
	}
	if got := lerNota(t, raiz, "carro"); got != "- C3.\n" {
		t.Errorf("nota = %q", got)
	}
	if n, err := v.Remover("carro", "C3."); err != nil || n != 1 {
		t.Fatalf("Remover da última = %d, %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(raiz, "carro.md")); !os.IsNotExist(err) {
		t.Errorf("o assunto vazio deveria sumir, Stat = %v", err)
	}
	if len(backups(t, raiz, "carro")) != 2 {
		t.Errorf("queria 2 backups, um por reescrita: %v", backups(t, raiz, "carro"))
	}
}

func TestAntigoQueNaoExisteListaAsLinhasENaoMexe(t *testing.T) {
	v, raiz := vaultComRelogio(t)
	gravarNota(t, raiz, "carro", "- C3.\n- Moto.\n")

	for nome, f := range map[string]func() (int, error){
		"substituir": func() (int, error) { return v.Substituir("carro", "Fusca.", "Corolla.") },
		"remover":    func() (int, error) { return v.Remover("carro", "Fusca.") },
	} {
		_, err := f()
		if err == nil || !strings.Contains(err.Error(), "- C3.") || !strings.Contains(err.Error(), "- Moto.") {
			t.Errorf("%s: erro = %v, queria a lista das linhas atuais", nome, err)
		}
	}
	if got := lerNota(t, raiz, "carro"); got != "- C3.\n- Moto.\n" {
		t.Errorf("a nota mudou: %q", got)
	}
	if b := backups(t, raiz, "carro"); len(b) != 0 {
		t.Errorf("backup sem reescrita: %v", b)
	}
}

func TestSubstituirOuRemoverEmAssuntoInexistenteEhErro(t *testing.T) {
	v, _ := vaultComRelogio(t)
	if _, err := v.Substituir("nada", "a", "b"); err == nil {
		t.Error("Substituir em assunto inexistente sem erro")
	}
	if _, err := v.Remover("nada", "a"); err == nil {
		t.Error("Remover em assunto inexistente sem erro")
	}
}

func TestSubstituirComTextoVazioEhErro(t *testing.T) {
	v, raiz := vaultComRelogio(t)
	gravarNota(t, raiz, "carro", "- C3.\n")
	for _, vazio := range []string{"", "   ", "\n"} {
		if _, err := v.Substituir("carro", "C3.", vazio); err == nil {
			t.Errorf("Substituir com novo %q sem erro", vazio)
		}
	}
	if _, err := v.Substituir("carro", "  ", "x"); err == nil {
		t.Error("Substituir com antigo vazio sem erro")
	}
	if got := lerNota(t, raiz, "carro"); got != "- C3.\n" {
		t.Errorf("a nota mudou: %q", got)
	}
}

func TestBackupGuardaSoAsVinteMaisNovas(t *testing.T) {
	v, raiz := vaultComRelogio(t)
	gravarNota(t, raiz, "contador", "- 0\n")
	// Assunto de prefixo parecido, com backups próprios: não entra na conta
	// nem perde versão quando o "contador" é podado.
	gravarNota(t, raiz, "contador-extra", "- x0\n")
	for i := 1; i <= 3; i++ {
		if _, err := v.Substituir("contador-extra", "x"+strconv.Itoa(i-1), "x"+strconv.Itoa(i)); err != nil {
			t.Fatal(err)
		}
	}

	for i := 1; i <= 25; i++ {
		if _, err := v.Substituir("contador", strconv.Itoa(i-1), strconv.Itoa(i)); err != nil {
			t.Fatalf("Substituir %d: %v", i, err)
		}
	}
	nomes := backups(t, raiz, "contador")
	if len(nomes) != 20 {
		t.Fatalf("%d backups, queria 20", len(nomes))
	}
	if extra := backups(t, raiz, "contador-extra"); len(extra) != 3 {
		t.Errorf("o assunto vizinho ficou com %d backups, queria 3", len(extra))
	}
	// O mais antigo que sobrou é o da 6ª reescrita (conteúdo "- 5").
	if b, _ := os.ReadFile(filepath.Join(raiz, ".historico", nomes[0])); string(b) != "- 5\n" {
		t.Errorf("backup mais antigo = %q, queria \"- 5\\n\"", b)
	}
}

func TestHistoricoNaoApareceComoAssunto(t *testing.T) {
	v, raiz := vaultComRelogio(t)
	gravarNota(t, raiz, "carro", "- Fusca.\n")
	if _, err := v.Substituir("carro", "Fusca.", "C3."); err != nil {
		t.Fatal(err)
	}

	assuntos, _ := v.Assuntos()
	if len(assuntos) != 1 || assuntos[0] != "carro" {
		t.Errorf("Assuntos = %v", assuntos)
	}
	notas, _ := v.Listar()
	if len(notas) != 1 {
		t.Errorf("Listar = %v", notas)
	}
	bloco, _ := v.Renderizar()
	if strings.Contains(bloco, "Fusca") {
		t.Errorf("o backup entrou no prompt:\n%s", bloco)
	}
}

func TestAcrescentarESubstituirConcorrentesNaoPerdemLinha(t *testing.T) {
	v, raiz := vaultComRelogio(t)
	gravarNota(t, raiz, "lista", "- base\n")
	var mu sync.Mutex
	relogio := v.agora
	v.agora = func() time.Time { mu.Lock(); defer mu.Unlock(); return relogio() }

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func(i int) { defer wg.Done(); _ = v.Acrescentar("lista", "item "+strconv.Itoa(i)) }(i)
		go func(i int) {
			defer wg.Done()
			_, _ = v.Substituir("lista", "base", "base")
		}(i)
	}
	wg.Wait()

	got := lerNota(t, raiz, "lista")
	for i := 0; i < 20; i++ {
		if !strings.Contains(got, "- item "+strconv.Itoa(i)+"\n") {
			t.Errorf("perdeu o item %d:\n%s", i, got)
		}
	}
}
