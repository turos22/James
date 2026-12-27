package ferramentas

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Spec 2026-10-15, D27 e D28: o Claude Code interativo dentro do tmux, com o
// Arthur vendo o CLI de verdade e o James reaproveitando a sessão aberta.

func TestNomeDaSessaoTmuxPorPasta(t *testing.T) {
	a := nomeDaSessaoTmux("/p/a", "consulta")
	if !strings.HasPrefix(a, "james-cc-") || strings.ContainsAny(a, "/.: ") {
		t.Errorf("nome inválido para o tmux: %q", a)
	}
	if a != nomeDaSessaoTmux("/p/a", "consulta") || a == nomeDaSessaoTmux("/p/b", "consulta") {
		t.Error("o nome tem que ser estável por pasta e diferente entre pastas")
	}
}

func TestConfiguracaoDosHooks(t *testing.T) {
	var cfg struct {
		Hooks map[string][]struct {
			Hooks []struct{ Type, Command string } `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(configuracaoDosHooks()), &cfg); err != nil {
		t.Fatalf("JSON inválido: %v", err)
	}
	for _, evento := range []string{"Stop", "UserPromptSubmit"} {
		h := cfg.Hooks[evento]
		if len(h) != 1 || len(h[0].Hooks) != 1 || !strings.Contains(h[0].Hooks[0].Command, "$JAMES_CC_EVENTOS") {
			t.Errorf("hook %s = %+v", evento, h)
		}
	}
}

func escreverEventos(t *testing.T, caminho string, eventos ...string) {
	t.Helper()
	arq, err := os.OpenFile(caminho, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer arq.Close()
	for _, e := range eventos {
		arq.WriteString(e + "\n\n")
	}
}

func TestLerEventosDesdeEOcupado(t *testing.T) {
	caminho := filepath.Join(t.TempDir(), "ev.jsonl")
	escreverEventos(t, caminho, `{"hook_event_name":"UserPromptSubmit"}`)
	ev, desde, err := lerEventosDesde(caminho, 0)
	if err != nil || len(ev) != 1 || !ocupado(ev) {
		t.Fatalf("ev=%v err=%v ocupado=%v", ev, err, ocupado(ev))
	}
	escreverEventos(t, caminho, `{"hook_event_name":"Stop","last_assistant_message":"feito"}`)
	novos, _, err := lerEventosDesde(caminho, desde)
	if err != nil || len(novos) != 1 || novos[0].Mensagem != "feito" {
		t.Fatalf("novos=%v err=%v", novos, err)
	}
	todos, _, _ := lerEventosDesde(caminho, 0)
	if ocupado(todos) {
		t.Error("depois do Stop deveria estar livre")
	}
	if ev, _, err := lerEventosDesde(filepath.Join(t.TempDir(), "nao-existe"), 0); err != nil || len(ev) != 0 {
		t.Errorf("arquivo ausente = sem eventos: %v %v", ev, err)
	}
}

func TestEstadoDaTela(t *testing.T) {
	confianca := "Quick safety check: Is this a project you created or one you trust?\n ❯ No, exit\n   Yes, I trust this folder"
	pronta := "❯ \n────\n  ⏵⏵ accept edits on (shift+tab to cycle)"
	if !telaPedeConfianca(confianca) || telaPronta(confianca) {
		t.Error("tela de confiança mal lida")
	}
	if !telaPronta(pronta) || telaPedeConfianca(pronta) {
		t.Error("tela pronta mal lida")
	}
}

func TestArgsDoInterativo(t *testing.T) {
	c := &ClaudeCode{Prompt: "p", Permitidos: []string{"node"}, Negados: []string{"rm"}}
	args := c.argsDoInterativo("consulta", "id-1", false)
	for _, quer := range [][2]string{
		{"--permission-mode", "acceptEdits"},
		{"--append-system-prompt", "p"}, {"--allowedTools", "Bash(node:*)"},
		{"--disallowedTools", "Bash(rm:*)"}, {"--session-id", "id-1"},
	} {
		i := slices.Index(args, quer[0])
		if i < 0 || args[i+1] != quer[1] {
			t.Errorf("faltou %s %s em %v", quer[0], quer[1], args)
		}
	}
	if slices.Contains(args, "-p") || slices.Contains(args, "--output-format") {
		t.Errorf("o interativo não usa -p nem --output-format: %v", args)
	}
	if i := slices.Index(args, "--settings"); i < 0 || !strings.Contains(args[i+1], "Stop") {
		t.Errorf("sem os hooks: %v", args)
	}
	if args := c.argsDoInterativo("consulta", "id-1", true); !slices.Contains(args, "--resume") || slices.Contains(args, "--session-id") {
		t.Errorf("retomar deveria usar --resume: %v", args)
	}
}

// tmuxFalso simula o tmux: sessões vivas, a tela de cada uma, e o que foi
// colado. Ao receber o Enter depois de um paste, grava os eventos de hook
// como o Claude Code faria.
type tmuxFalso struct {
	mu       sync.Mutex
	vivas    map[string]bool
	tela     string
	comandos [][]string
	colado   []string
	eventos  string
	resposta string
	buffer   string
	semStop  bool
	// clientes: sessões com um terminal anexado (tmux list-clients).
	clientes map[string]bool
	// morreAposCapturas: depois de N capture-pane, a sessão acaba (o Arthur
	// escolheu "No, exit"). Zero desliga.
	morreAposCapturas int
	capturas          int
	// respostaPeloPedido: a resposta repete o que foi colado.
	respostaPeloPedido bool
	atrasoNoPaste      time.Duration
}

func (f *tmuxFalso) rodar(_ context.Context, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.comandos = append(f.comandos, args)
	switch args[0] {
	case "has-session":
		if f.vivas[args[2]] {
			return nil, nil
		}
		return nil, os.ErrNotExist
	case "new-session":
		f.vivas[args[slices.Index(args, "-s")+1]] = true
		for i, a := range args {
			if a == "-e" && strings.HasPrefix(args[i+1], "JAMES_CC_EVENTOS=") {
				f.eventos = strings.TrimPrefix(args[i+1], "JAMES_CC_EVENTOS=")
			}
		}
	case "capture-pane":
		f.capturas++
		if f.morreAposCapturas > 0 && f.capturas > f.morreAposCapturas {
			f.vivas[args[len(args)-1]] = false
			return nil, os.ErrNotExist
		}
		return []byte(f.tela), nil
	case "list-clients":
		if f.clientes[args[len(args)-1]] {
			return []byte("/dev/pts/3: " + args[len(args)-1] + "\n"), nil
		}
		return nil, nil
	case "load-buffer":
		b, _ := os.ReadFile(args[len(args)-1])
		f.buffer = string(b)
	case "paste-buffer":
		time.Sleep(f.atrasoNoPaste)
		f.colado = append(f.colado, f.buffer)
	case "send-keys":
		if args[len(args)-1] == "Enter" && f.eventos != "" && !f.semStop {
			arq, _ := os.OpenFile(f.eventos, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
			arq.WriteString(`{"hook_event_name":"UserPromptSubmit"}` + "\n")
			resposta := f.resposta
			if f.respostaPeloPedido {
				resposta = "resposta a: " + f.colado[len(f.colado)-1]
			}
			b, _ := json.Marshal(map[string]string{"hook_event_name": "Stop", "last_assistant_message": resposta})
			arq.Write(append(b, '\n'))
			arq.Close()
		}
	}
	return nil, nil
}

func interativoDeTeste(t *testing.T, f *tmuxFalso) (*Interativo, *int) {
	t.Helper()
	aberturas := 0
	return &Interativo{
		Pasta:    filepath.Join(t.TempDir(), "eventos"),
		Terminal: []string{"terminal-falso", "-e"},
		tmux:     f.rodar,
		abrir: func([]string) (func() bool, error) {
			aberturas++
			return func() bool { return true }, nil
		},
		intervalo: time.Millisecond,
	}, &aberturas
}

func TestInterativoSobeColaEDevolveAResposta(t *testing.T) {
	f := &tmuxFalso{vivas: map[string]bool{}, tela: "❯ \n ⏵⏵ accept edits on", resposta: "Criei o teste e ele passou."}
	in, aberturas := interativoDeTeste(t, f)
	c := &ClaudeCode{Prompt: "p"}

	resposta, err := in.Perguntar(context.Background(), c, "/p/proj", "consulta", "id-1", "linha 1\nlinha 2")
	if err != nil {
		t.Fatal(err)
	}
	if resposta != "Criei o teste e ele passou." {
		t.Errorf("resposta = %q", resposta)
	}
	if len(f.colado) != 1 || f.colado[0] != "linha 1\nlinha 2" {
		t.Errorf("colado = %q: a instrução tem que ir inteira, como bloco", f.colado)
	}
	if *aberturas != 1 {
		t.Errorf("aberturas = %d", *aberturas)
	}
	for _, c := range f.comandos {
		if c[0] == "paste-buffer" && !slices.Contains(c, "-p") {
			t.Errorf("paste-buffer sem -p: o texto de várias linhas chegaria quebrado (%v)", c)
		}
	}
	var subiu []string
	for _, c := range f.comandos {
		if c[0] == "new-session" {
			subiu = c
		}
	}
	if !slices.Contains(subiu, "claude") || !slices.Contains(subiu, "/p/proj") || !slices.Contains(subiu, "-u") {
		t.Errorf("new-session = %v: tem que rodar o claude na pasta e tirar as variáveis ANTHROPIC_*", subiu)
	}

	// Segunda chamada: a sessão está viva, reaproveita (sem new-session nova).
	f.resposta = "Agora imprime 100."
	antes := len(f.comandos)
	resposta, err = in.Perguntar(context.Background(), c, "/p/proj", "consulta", "id-1", "muda para 10*10")
	if err != nil || resposta != "Agora imprime 100." {
		t.Fatalf("2ª: %q %v", resposta, err)
	}
	for _, c := range f.comandos[antes:] {
		if c[0] == "new-session" {
			t.Error("subiu outra sessão com a primeira ainda viva")
		}
	}
	if *aberturas != 1 {
		t.Errorf("abriu outra janela com a primeira aberta: %d", *aberturas)
	}
}

func TestInterativoEsperaAConfiancaENaoResponde(t *testing.T) {
	f := &tmuxFalso{vivas: map[string]bool{}, tela: "Is this a project you created or one you trust?\n ❯ No, exit", semStop: true}
	in, _ := interativoDeTeste(t, f)
	ctx, cancelar := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancelar()

	_, err := in.Perguntar(ctx, &ClaudeCode{}, "/p/nova", "consulta", "id-2", "x")
	if err == nil || !strings.Contains(err.Error(), "confiança") {
		t.Errorf("erro = %v, queria o pedido para aceitar a confiança na janela", err)
	}
	for _, c := range f.comandos {
		if c[0] == "send-keys" || c[0] == "paste-buffer" {
			t.Errorf("o James respondeu a tela de confiança por conta própria: %v", c)
		}
	}
}

func TestInterativoEsperaFicarLivre(t *testing.T) {
	f := &tmuxFalso{vivas: map[string]bool{}, tela: "❯ \n ⏵⏵ accept edits on (shift+tab to cycle) · esc to interrupt", resposta: "ok"}
	in, _ := interativoDeTeste(t, f)
	nome := nomeDaSessaoTmux("/p/ocupada", "consulta")
	f.vivas[nome] = true
	eventos := in.arquivoDeEventos(nome)
	os.MkdirAll(filepath.Dir(eventos), 0o755)
	escreverEventos(t, eventos, `{"hook_event_name":"UserPromptSubmit"}`) // o Arthur está usando
	f.eventos = eventos

	ctx, cancelar := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancelar()
	if _, err := in.Perguntar(ctx, &ClaudeCode{}, "/p/ocupada", "consulta", "id-3", "x"); err == nil || !strings.Contains(err.Error(), "ocupado") {
		t.Errorf("erro = %v, queria esperar o Claude Code ficar livre", err)
	}
	if len(f.colado) != 0 {
		t.Error("colou com o Claude Code ocupado")
	}
}

func TestClaudeCodeUsaOInterativoQuandoExiste(t *testing.T) {
	f := &tmuxFalso{vivas: map[string]bool{}, tela: "❯ \n ⏵⏵ accept edits on", resposta: strings.Repeat("é", 8001)}
	in, _ := interativoDeTeste(t, f)
	semJanela := 0
	c := &ClaudeCode{
		Diretorio:  t.TempDir(),
		Interativo: in,
		Executor: func(context.Context, string, []string) ([]byte, error) {
			semJanela++
			return []byte(`{"result":"modo sem janela","is_error":false}`), nil
		},
	}
	saida, err := c.Executar(ComSessao(context.Background(), "s1"), map[string]any{"instrucao": "faz X"})
	if err != nil {
		t.Fatal(err)
	}
	if semJanela != 0 {
		t.Error("rodou o modo sem janela com o interativo disponível")
	}
	if !strings.Contains(saida, "[resposta do Claude Code cortada: 8001 caracteres]") {
		t.Errorf("a resposta do interativo também tem que ser cortada: %d caracteres", len([]rune(saida)))
	}
}

// Revisão de 2026-12-27: o Stop não dispara quando o Arthur interrompe com Esc
// (nem quando o CLI fecha no meio); o UserPromptSubmit sem par deixava a sessão
// "ocupada" para sempre. Ocupado de verdade é o hook E a tela trabalhando.
func TestInterrupcaoComEscNaoDeixaOcupadoPreso(t *testing.T) {
	f := &tmuxFalso{vivas: map[string]bool{}, tela: "❯ \n ⏵⏵ accept edits on (shift+tab to cycle)", resposta: "ok"}
	in, _ := interativoDeTeste(t, f)
	nome := nomeDaSessaoTmux("/p/esc", "consulta")
	f.vivas[nome] = true
	eventos := in.arquivoDeEventos(nome)
	os.MkdirAll(filepath.Dir(eventos), 0o755)
	escreverEventos(t, eventos, `{"hook_event_name":"UserPromptSubmit"}`)
	f.eventos = eventos

	ctx, cancelar := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelar()
	if r, err := in.Perguntar(ctx, &ClaudeCode{}, "/p/esc", "consulta", "id", "x"); err != nil || r != "ok" {
		t.Errorf("r=%q err=%v: a tela parada vale mais que o UserPromptSubmit sem Stop", r, err)
	}
}

func TestSessaoNovaComecaSemEventosVelhos(t *testing.T) {
	f := &tmuxFalso{vivas: map[string]bool{}, tela: "❯ \n ⏵⏵ accept edits on", resposta: "ok"}
	in, _ := interativoDeTeste(t, f)
	eventos := in.arquivoDeEventos(nomeDaSessaoTmux("/p/nova", "consulta"))
	os.MkdirAll(filepath.Dir(eventos), 0o755)
	escreverEventos(t, eventos, `{"hook_event_name":"Stop","last_assistant_message":"resposta velha"}`)

	if r, err := in.Perguntar(context.Background(), &ClaudeCode{}, "/p/nova", "consulta", "id", "x"); err != nil || r != "ok" {
		t.Errorf("r=%q err=%v: sessão nova não pode ler evento da anterior", r, err)
	}
	if b, _ := os.ReadFile(eventos); strings.Contains(string(b), "resposta velha") {
		t.Errorf("o arquivo de eventos guardou a sessão anterior (cresce para sempre):\n%s", b)
	}
}

func TestCLIFechadoNaEsperaDevolveNaHora(t *testing.T) {
	f := &tmuxFalso{vivas: map[string]bool{}, tela: "Is this a project you created or one you trust?", morreAposCapturas: 2}
	in, _ := interativoDeTeste(t, f)
	ctx, cancelar := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelar()

	inicio := time.Now()
	_, err := in.Perguntar(ctx, &ClaudeCode{}, "/p/exit", "consulta", "id", "x")
	if err == nil || !strings.Contains(err.Error(), "fechado") {
		t.Errorf("erro = %v, queria dizer que o Claude Code foi fechado", err)
	}
	if d := time.Since(inicio); d > time.Second {
		t.Errorf("levou %s: esperou o prazo em vez de notar a sessão morta", d)
	}
}

func TestDuasChamadasNaMesmaPastaNaoTrocamRespostas(t *testing.T) {
	f := &tmuxFalso{vivas: map[string]bool{}, tela: "❯ \n ⏵⏵ accept edits on", respostaPeloPedido: true, atrasoNoPaste: 20 * time.Millisecond}
	in, _ := interativoDeTeste(t, f)
	f.vivas[nomeDaSessaoTmux("/p/dupla", "consulta")] = true
	f.eventos = in.arquivoDeEventos(nomeDaSessaoTmux("/p/dupla", "consulta"))
	os.MkdirAll(filepath.Dir(f.eventos), 0o755)

	var wg sync.WaitGroup
	respostas := make([]string, 2)
	for i, pedido := range []string{"pedido A", "pedido B"} {
		wg.Add(1)
		go func(i int, pedido string) {
			defer wg.Done()
			respostas[i], _ = in.Perguntar(context.Background(), &ClaudeCode{}, "/p/dupla", "consulta", "id", pedido)
		}(i, pedido)
	}
	wg.Wait()
	if respostas[0] != "resposta a: pedido A" || respostas[1] != "resposta a: pedido B" {
		t.Errorf("respostas = %q: cada chamada tem que receber a resposta ao próprio pedido", respostas)
	}
}

func TestJanelaJaAnexadaDepoisDeReiniciarNaoAbreOutra(t *testing.T) {
	f := &tmuxFalso{vivas: map[string]bool{}, tela: "❯ \n ⏵⏵ accept edits on", resposta: "ok", clientes: map[string]bool{}}
	in, aberturas := interativoDeTeste(t, f)
	nome := nomeDaSessaoTmux("/p/reinicio", "consulta")
	f.vivas[nome] = true
	f.clientes[nome] = true // o Konsole de antes do reinício continua anexado
	f.eventos = in.arquivoDeEventos(nome)
	os.MkdirAll(filepath.Dir(f.eventos), 0o755)

	if _, err := in.Perguntar(context.Background(), &ClaudeCode{}, "/p/reinicio", "consulta", "id", "x"); err != nil {
		t.Fatal(err)
	}
	if *aberturas != 0 {
		t.Errorf("abriu %d janela(s) com uma já anexada", *aberturas)
	}
}

// Security-review de 2026-12-27: o jamesd carrega o .env no próprio ambiente, e
// o Claude Code (sem pedir permissões no modo trabalho) e o servidor do tmux o
// herdavam inteiro, com a chave do James e a senha do banco.
func TestAmbienteSemSegredos(t *testing.T) {
	entrada := []string{
		"PATH=/usr/bin", "HOME=/home/x", "LANG=pt_BR.UTF-8", "ANTHROPIC_MODEL=claude",
		"ANTHROPIC_API_KEY=a", "CLAUDE_API_KEY=b", "GEMINI_API_KEY=c", "TAVILY_API_KEY=d",
		"POSTGRES_PASSWORD=e", "DATABASE_URL=postgres://u:p@h/db", "GITHUB_TOKEN=f", "QUALQUER_SECRET=g",
	}
	saida := AmbienteSemSegredos(entrada)
	for _, fica := range []string{"PATH=/usr/bin", "HOME=/home/x", "LANG=pt_BR.UTF-8", "ANTHROPIC_MODEL=claude"} {
		if !slices.Contains(saida, fica) {
			t.Errorf("tirou %q, que não é segredo", fica)
		}
	}
	for _, v := range saida {
		for _, segredo := range []string{"ANTHROPIC_API_KEY", "CLAUDE_API_KEY", "GEMINI_API_KEY", "TAVILY_API_KEY", "POSTGRES_PASSWORD", "DATABASE_URL", "GITHUB_TOKEN", "QUALQUER_SECRET"} {
			if strings.HasPrefix(v, segredo+"=") {
				t.Errorf("deixou %q no ambiente do Claude Code", segredo)
			}
		}
	}
}

func TestTmuxDoJamesUsaSocketProprioEAmbienteLimpo(t *testing.T) {
	t.Setenv("CLAUDE_API_KEY", "segredo-de-teste")
	cmd := comandoTmux(context.Background(), "has-session", "-t", "x")
	if len(cmd.Args) < 3 || cmd.Args[1] != "-L" || cmd.Args[2] != socketDoTmux {
		t.Errorf("args = %v: o James tem que usar o próprio servidor do tmux, não o do Arthur", cmd.Args)
	}
	if cmd.Env == nil {
		t.Fatal("Env nil herda o ambiente inteiro do jamesd")
	}
	for _, v := range cmd.Env {
		if strings.HasPrefix(v, "CLAUDE_API_KEY=") {
			t.Error("o servidor do tmux herdaria a chave do James")
		}
	}
}

func TestJanelaAnexaNoSocketDoJames(t *testing.T) {
	f := &tmuxFalso{vivas: map[string]bool{}, tela: "❯ \n ⏵⏵ accept edits on", resposta: "ok"}
	in, _ := interativoDeTeste(t, f)
	var abriu []string
	in.abrir = func(args []string) (func() bool, error) { abriu = args; return func() bool { return true }, nil }
	if _, err := in.Perguntar(context.Background(), &ClaudeCode{}, "/p/socket", "consulta", "id", "x"); err != nil {
		t.Fatal(err)
	}
	i := slices.Index(abriu, "tmux")
	if i < 0 || len(abriu) < i+4 || abriu[i+1] != "-L" || abriu[i+2] != socketDoTmux || abriu[i+3] != "attach" {
		t.Errorf("janela = %v: o attach tem que ir ao socket do James", abriu)
	}
}
