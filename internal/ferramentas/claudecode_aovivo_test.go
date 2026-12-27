package ferramentas

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// Spec 2026-10-15, D25: o Claude Code em stream-json, uma janela ao vivo com o
// que ele faz, e o James recebendo só o resultado final.

func fixtureDoStream(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/claude_stream.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestMontarArgsPedeStreamJSON(t *testing.T) {
	args := MontarArgs("x", "", false)
	i := slices.Index(args, "--output-format")
	if i < 0 || args[i+1] != "stream-json" || !slices.Contains(args, "--verbose") {
		t.Errorf("args = %v, queria --output-format stream-json --verbose", args)
	}
}

func TestResultadoDoStreamAchaOResultFinal(t *testing.T) {
	res, err := resultadoDoStream(fixtureDoStream(t))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.Result, "Criei o `ola.txt`") || res.IsError {
		t.Errorf("res = %+v", res)
	}
}

func TestResultadoDoStreamAceitaOJSONUnicoAntigo(t *testing.T) {
	res, err := resultadoDoStream([]byte(`{"result":"ok","is_error":false}`))
	if err != nil || res.Result != "ok" {
		t.Errorf("res=%+v err=%v", res, err)
	}
}

func TestResultadoDoStreamSemResultEhErro(t *testing.T) {
	b := fixtureDoStream(t)
	var semResult [][]byte
	for _, l := range bytes.Split(b, []byte("\n")) {
		if !bytes.Contains(l, []byte(`"type": "result"`)) {
			semResult = append(semResult, l)
		}
	}
	if _, err := resultadoDoStream(bytes.Join(semResult, []byte("\n"))); err == nil {
		t.Error("stream sem a linha result deveria ser erro")
	}
}

func TestLinhasLegiveisDoStream(t *testing.T) {
	var todas []string
	for _, l := range bytes.Split(fixtureDoStream(t), []byte("\n")) {
		todas = append(todas, linhasLegiveis(l)...)
	}
	texto := strings.Join(todas, "\n")
	for _, quer := range []string{
		"+ criou /tmp/pasta/ola.txt",
		"$ node -e 'console.log(1+1)'",
		"  │ 2",
		"Claude: Criei o `ola.txt`",
		"— terminou",
	} {
		if !strings.Contains(texto, quer) {
			t.Errorf("faltou %q em:\n%s", quer, texto)
		}
	}
	if strings.Contains(texto, "rate_limit") || strings.Contains(texto, "task_summary") {
		t.Errorf("evento de sistema vazou para a janela:\n%s", texto)
	}
}

func TestLinhasLegiveisDeErroEDeEdicao(t *testing.T) {
	casos := map[string]string{
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Edit","input":{"file_path":"/p/a.go"}}]}}`:   "✎ editou /p/a.go",
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Read","input":{"file_path":"/p/a.go"}}]}}`:   "lendo /p/a.go",
		`{"type":"user","message":{"content":[{"type":"tool_result","is_error":true,"content":"Permission denied: rm"}]}}`: "  ✗ Permission denied: rm",
		`{"type":"result","subtype":"error_max_turns","is_error":true,"result":""}`:                                        "— terminou com erro —",
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Grep","input":{"pattern":"func main"}}]}}`:   "procurando func main",
	}
	for linha, quer := range casos {
		got := strings.Join(linhasLegiveis([]byte(linha)), "\n")
		if !strings.Contains(got, quer) {
			t.Errorf("linhasLegiveis(%s) = %q, queria %q", linha, got, quer)
		}
	}
	// Confirmação de escrita é ruído: o "+ criou"/"✎ editou" já disse.
	ruido := `{"type":"user","message":{"content":[{"type":"tool_result","content":"The file /p/a.go has been updated successfully. (file state is current)"}]}}`
	if got := linhasLegiveis([]byte(ruido)); len(got) != 0 {
		t.Errorf("confirmação de edição apareceu: %q", got)
	}
	if got := linhasLegiveis([]byte("isto não é json")); len(got) != 0 {
		t.Errorf("linha inválida deveria sumir: %q", got)
	}
}

func janelaDeTeste(t *testing.T) (*JanelaAoVivo, *int, *bool) {
	t.Helper()
	aberturas := 0
	viva := false
	j := &JanelaAoVivo{
		Caminho:  filepath.Join(t.TempDir(), "claude-code.log"),
		Terminal: []string{"terminal-falso", "-e", "tail"},
		abrir: func(args []string) (func() bool, error) {
			aberturas++
			viva = true
			return func() bool { return viva }, nil
		},
	}
	return j, &aberturas, &viva
}

func TestJanelaAoVivoCabecalhoEPermissao(t *testing.T) {
	j, _, _ := janelaDeTeste(t)
	if err := j.Comecar("/p/teste", "corrige o teste", "id-123"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(j.Caminho)
	if err != nil {
		t.Fatal(err)
	}
	for _, quer := range []string{"/p/teste", "corrige o teste", "cd '/p/teste' && claude --resume id-123"} {
		if !strings.Contains(string(b), quer) {
			t.Errorf("cabeçalho sem %q:\n%s", quer, b)
		}
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(j.Caminho); info.Mode().Perm() != 0o600 {
			t.Errorf("permissão = %v, queria 0600", info.Mode().Perm())
		}
	}
	j.Escrever([]string{"$ go test ./..."})
	b, _ = os.ReadFile(j.Caminho)
	if !strings.HasSuffix(string(b), "$ go test ./...\n") {
		t.Errorf("Escrever não acrescentou: %q", b)
	}
}

func TestJanelaAoVivoAbreUmaVezEReabreSeFechar(t *testing.T) {
	j, aberturas, viva := janelaDeTeste(t)
	for i := 0; i < 3; i++ {
		if err := j.Comecar("/p", "x", "id"); err != nil {
			t.Fatal(err)
		}
	}
	if *aberturas != 1 {
		t.Errorf("abriu %d janelas com uma já aberta, queria 1", *aberturas)
	}
	*viva = false // o Arthur fechou a janela
	if err := j.Comecar("/p", "x", "id"); err != nil {
		t.Fatal(err)
	}
	if *aberturas != 2 {
		t.Errorf("não reabriu depois de fechada: %d aberturas", *aberturas)
	}
}

func TestJanelaAoVivoSemTerminalSoGravaOLog(t *testing.T) {
	j, aberturas, _ := janelaDeTeste(t)
	j.Terminal = nil
	if err := j.Comecar("/p", "x", ""); err != nil {
		t.Fatal(err)
	}
	if *aberturas != 0 {
		t.Error("abriu janela sem terminal configurado")
	}
	b, _ := os.ReadFile(j.Caminho)
	if strings.Contains(string(b), "--resume") {
		t.Errorf("sem sessão não há como retomar, mas o cabeçalho manda:\n%s", b)
	}
}

// O executor de verdade lê a saída em fluxo e escreve na janela enquanto o
// Claude Code trabalha. Um "claude" falso no PATH imprime a fixture.
func TestClaudeCodeEscreveNaJanelaEnquantoRoda(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("script de shell")
	}
	bin := t.TempDir()
	fixture, _ := filepath.Abs("testdata/claude_stream.jsonl")
	script := "#!/bin/sh\ncat '" + fixture + "'\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	j, aberturas, _ := janelaDeTeste(t)
	c := NovoClaudeCode()
	c.Diretorio = t.TempDir()
	c.AoVivo = j

	saida, err := c.Executar(ComSessao(context.Background(), "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"), map[string]any{"instrucao": "faz X"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(saida, "Criei o `ola.txt`") {
		t.Errorf("o James deveria receber só o resultado final: %q", saida)
	}
	log, _ := os.ReadFile(j.Caminho)
	for _, quer := range []string{"faz X", "$ node -e 'console.log(1+1)'", "+ criou /tmp/pasta/ola.txt", "— terminou"} {
		if !strings.Contains(string(log), quer) {
			t.Errorf("a janela não mostrou %q:\n%s", quer, log)
		}
	}
	if *aberturas != 1 {
		t.Errorf("aberturas = %d", *aberturas)
	}
}
