package ferramentas

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Claude Code interativo (spec 2026-10-15, D27 e D28): o CLI de verdade roda
// dentro do tmux, uma sessão por pasta, e um Konsole fica preso nela. O Arthur
// vê e pode digitar; o James cola a instrução e espera o hook Stop do próprio
// Claude Code, que traz a resposta final. Com a sessão aberta, a próxima
// chamada na mesma pasta entra nela.
//
// Medido no spike de 2026-10-27 (Claude Code 2.1.295): o Stop dispara com o
// session_id passado em --session-id e com last_assistant_message; texto de
// várias linhas colado com paste-buffer -p chega como uma mensagem só.

// Interativo guarda o estado das sessões interativas abertas.
type Interativo struct {
	// Pasta dos arquivos de eventos dos hooks (um por sessão do tmux).
	Pasta string
	// Terminal é o comando da janela sem o "tmux attach" (ex.: konsole -p … -e).
	Terminal []string

	tmux      func(ctx context.Context, args ...string) ([]byte, error)
	abrir     func(args []string) (func() bool, error)
	intervalo time.Duration

	mu      sync.Mutex
	janelas map[string]func() bool
	// vagas: uma chamada por sessão do tmux de cada vez; duas coladas juntas
	// trocariam as respostas (cada uma pegaria o primeiro Stop).
	vagas map[string]*sync.Mutex
}

// NovoInterativo usa o tmux e o terminal de verdade. Devolve nil quando não há
// tmux ou terminal: aí o Claude Code roda no modo sem janela (D25).
func NovoInterativo(pasta string, terminal []string, procurar func(string) (string, error)) *Interativo {
	if len(terminal) == 0 {
		return nil
	}
	if _, err := procurar("tmux"); err != nil {
		return nil
	}
	return &Interativo{Pasta: pasta, Terminal: terminal, tmux: rodarTmux, abrir: abrirTerminal, intervalo: 300 * time.Millisecond}
}

// socketDoTmux: o James usa um servidor do tmux só dele. Se usasse o padrão e
// fosse quem o inicia, o servidor guardaria o ambiente do jamesd e toda sessão
// do Arthur herdaria; e uma limpeza do James não esbarra nas sessões dele.
const socketDoTmux = "james"

func comandoTmux(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "tmux", append([]string{"-L", socketDoTmux}, args...)...)
	cmd.Env = AmbienteSemSegredos(os.Environ())
	return cmd
}

func rodarTmux(ctx context.Context, args ...string) ([]byte, error) {
	cmd := comandoTmux(ctx, args...)
	var saida, erro bytes.Buffer
	cmd.Stdout, cmd.Stderr = &saida, &erro
	if err := cmd.Run(); err != nil {
		return saida.Bytes(), fmt.Errorf("tmux %s: %w: %s", args[0], err, strings.TrimSpace(erro.String()))
	}
	return saida.Bytes(), nil
}

// nomeDaSessaoTmux é estável por pasta e só tem caracteres que o tmux aceita.
func nomeDaSessaoTmux(pasta, modo string) string {
	h := sha1.Sum([]byte(pasta))
	return "james-cc-" + modo + "-" + hex.EncodeToString(h[:])[:10]
}

func (in *Interativo) arquivoDeEventos(nome string) string {
	caminho, err := filepath.Abs(filepath.Join(in.Pasta, nome+".jsonl"))
	if err != nil {
		return filepath.Join(in.Pasta, nome+".jsonl")
	}
	return caminho
}

// configuracaoDosHooks: Stop (fim de cada resposta, com last_assistant_message)
// e UserPromptSubmit (começo, para saber que está ocupado) acrescentam o JSON
// do evento ao arquivo da sessão. A variável vem do new-session.
func configuracaoDosHooks() string {
	comando := `cat >> "$JAMES_CC_EVENTOS"; echo >> "$JAMES_CC_EVENTOS"`
	gancho := []map[string]any{{"hooks": []map[string]string{{"type": "command", "command": comando}}}}
	b, _ := json.Marshal(map[string]any{"hooks": map[string]any{"Stop": gancho, "UserPromptSubmit": gancho}})
	return string(b)
}

// argsDoInterativo é a linha do claude interativo, sem -p. As skills e a
// configuração do Arthur valem nos dois modos (D29). Trabalho: sem perguntar
// permissões, só com os negados (D31). Consulta: acceptEdits e as listas (D34).
func (c *ClaudeCode) argsDoInterativo(modo, sessaoID string, retomar bool) []string {
	var args []string
	if modo == modoTrabalho {
		args = []string{"--dangerously-skip-permissions"}
	} else {
		args = []string{"--permission-mode", "acceptEdits"}
	}
	if c.Prompt != "" {
		args = append(args, "--append-system-prompt", c.Prompt)
	}
	if len(c.Permitidos) > 0 && modo != modoTrabalho {
		args = append(args, "--allowedTools", regrasDeBash(c.Permitidos))
	}
	if len(c.Negados) > 0 {
		args = append(args, "--disallowedTools", regrasDeBash(c.Negados))
	}
	args = append(args, "--settings", configuracaoDosHooks())
	if retomar {
		return append(args, "--resume", sessaoID)
	}
	return append(args, "--session-id", sessaoID)
}

type eventoDeHook struct {
	Nome     string `json:"hook_event_name"`
	Mensagem string `json:"last_assistant_message"`
}

// lerEventosDesde lê os eventos a partir do byte desde e devolve até onde leu.
func lerEventosDesde(caminho string, desde int64) ([]eventoDeHook, int64, error) {
	arq, err := os.Open(caminho)
	if os.IsNotExist(err) {
		return nil, desde, nil
	}
	if err != nil {
		return nil, desde, err
	}
	defer arq.Close()
	if _, err := arq.Seek(desde, 0); err != nil {
		return nil, desde, err
	}
	var eventos []eventoDeHook
	leitor := bufio.NewReader(arq)
	lido := desde
	for {
		linha, err := leitor.ReadBytes('\n')
		if err != nil { // linha sem \n ainda está sendo escrita: lê na próxima
			break
		}
		lido += int64(len(linha))
		var e eventoDeHook
		if json.Unmarshal(bytes.TrimSpace(linha), &e) == nil && e.Nome != "" {
			eventos = append(eventos, e)
		}
	}
	return eventos, lido, nil
}

// ocupado: o último evento de começo/fim é um começo sem fim.
func ocupado(eventos []eventoDeHook) bool {
	for i := len(eventos) - 1; i >= 0; i-- {
		switch eventos[i].Nome {
		case "UserPromptSubmit":
			return true
		case "Stop":
			return false
		}
	}
	return false
}

func telaPedeConfianca(tela string) bool {
	return strings.Contains(tela, "trust this folder") || strings.Contains(tela, "one you trust")
}

// telaPedeAceite: o aviso do --dangerously-skip-permissions (D31). Fica com o
// Arthur, como a confiança na pasta.
func telaPedeAceite(tela string) bool {
	return strings.Contains(tela, "Bypass Permissions mode") && strings.Contains(tela, "I accept")
}

// trabalhando: a linha de modo só mostra "esc to interrupt" com uma resposta em
// curso. O Stop não dispara quando o Arthur interrompe com Esc, então o hook
// sozinho deixaria a sessão "ocupada" para sempre.
func trabalhando(tela string) bool {
	return strings.Contains(tela, "esc to interrupt")
}

// telaPronta: a linha de modo (acceptEdits ou bypass) só aparece com a caixa
// de texto; as telas de confiança e de aviso não a têm (medido no spike).
func telaPronta(tela string) bool {
	return strings.Contains(tela, "accept edits") || strings.Contains(tela, "bypass permissions on")
}

// conversaExiste diz se o Claude Code já gravou essa sessão (aí é --resume:
// --session-id de novo dá "Session ID already in use").
func conversaExiste(sessaoID string) bool {
	home, err := os.UserHomeDir()
	if err != nil || sessaoID == "" {
		return false
	}
	achados, _ := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", sessaoID+".jsonl"))
	return len(achados) > 0
}

// Perguntar sobe (ou reaproveita) a sessão da pasta, abre a janela, espera o
// CLI ficar pronto e livre, cola a instrução e devolve a resposta final.
func (in *Interativo) Perguntar(ctx context.Context, c *ClaudeCode, pasta, modo, sessaoID, instrucao string) (string, error) {
	nome := nomeDaSessaoTmux(pasta, modo)
	vaga := in.vaga(nome)
	vaga.Lock()
	defer vaga.Unlock()
	eventos := in.arquivoDeEventos(nome)
	if err := os.MkdirAll(filepath.Dir(eventos), 0o700); err != nil {
		return "", err
	}

	if _, err := in.tmux(ctx, "has-session", "-t", nome); err != nil {
		id := sessaoID
		// Sessão nova começa sem os eventos da anterior (e o arquivo não
		// cresce para sempre).
		if err := os.WriteFile(eventos, nil, 0o600); err != nil {
			return "", err
		}
		comando := []string{"new-session", "-d", "-s", nome, "-x", "200", "-y", "50", "-c", pasta,
			"-e", "JAMES_CC_EVENTOS=" + eventos, "--",
			"env", "-u", "ANTHROPIC_API_KEY", "-u", "ANTHROPIC_BASE_URL", "-u", "ANTHROPIC_AUTH_TOKEN", "claude"}
		comando = append(comando, c.argsDoInterativo(modo, id, conversaExiste(id))...)
		if _, err := in.tmux(ctx, comando...); err != nil {
			return "", fmt.Errorf("não consegui abrir o Claude Code: %w", err)
		}
		// O modo trabalho vale para a sessão inteira: só a primeira mensagem
		// liga (D31).
		if modo == modoTrabalho {
			instrucao = "/modo-trabalho " + instrucao
		}
	}
	in.garantirJanela(ctx, nome)

	// Pronto (passou da tela de confiança) e livre (o Arthur não está no meio
	// de uma resposta). Os eventos são lidos aos poucos, a partir de onde parou.
	var desde int64
	ocupadoPeloHook := false
	for {
		tela, errTela := in.tmux(ctx, "capture-pane", "-p", "-t", nome)
		if errTela != nil {
			if _, err := in.tmux(ctx, "has-session", "-t", nome); err != nil {
				return "", errors.New("o Claude Code foi fechado na janela (talvez em 'No, exit'); peça de novo para eu abrir outro")
			}
		}
		novos, lido, _ := lerEventosDesde(eventos, desde)
		desde = lido
		if len(novos) > 0 {
			ocupadoPeloHook = ocupado(novos)
		}
		ocupadoDeVerdade := ocupadoPeloHook && trabalhando(string(tela))
		if telaPronta(string(tela)) && !ocupadoDeVerdade {
			break
		}
		if err := in.esperar(ctx); err != nil {
			switch {
			case telaPedeAceite(string(tela)):
				return "", errors.New("o Claude Code está mostrando o aviso do modo sem permissões: aceite na janela dele (uma vez) e peça de novo")
			case telaPedeConfianca(string(tela)):
				return "", errors.New("o Claude Code está pedindo confiança na pasta " + pasta + ": aceite na janela dele e peça de novo")
			case ocupadoDeVerdade:
				return "", errors.New("o Claude Code está ocupado na janela (alguém está usando); tente quando ele terminar")
			}
			return "", errors.New("o Claude Code não ficou pronto na janela; veja a janela e peça de novo")
		}
	}

	temporario, err := os.CreateTemp("", "james-cc-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(temporario.Name())
	temporario.WriteString(instrucao)
	temporario.Close()
	if _, err := in.tmux(ctx, "load-buffer", "-b", "james", temporario.Name()); err != nil {
		return "", err
	}
	if _, err := in.tmux(ctx, "paste-buffer", "-p", "-d", "-b", "james", "-t", nome); err != nil {
		return "", err
	}
	time.Sleep(3 * in.intervalo)
	if _, err := in.tmux(ctx, "send-keys", "-t", nome, "Enter"); err != nil {
		return "", err
	}

	for {
		novos, _, _ := lerEventosDesde(eventos, desde)
		for _, e := range novos {
			if e.Nome == "Stop" {
				return e.Mensagem, nil
			}
		}
		if err := in.esperar(ctx); err != nil {
			return "", errors.New("o Claude Code não terminou a tempo; a janela continua aberta com o que ele fez")
		}
	}
}

func (in *Interativo) esperar(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(in.intervalo):
		return nil
	}
}

func (in *Interativo) vaga(nome string) *sync.Mutex {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.vagas == nil {
		in.vagas = map[string]*sync.Mutex{}
	}
	if in.vagas[nome] == nil {
		in.vagas[nome] = &sync.Mutex{}
	}
	return in.vagas[nome]
}

// garantirJanela abre o Konsole preso na sessão se não houver um aberto. Falha
// em abrir não impede a chamada: o CLI roda no tmux do mesmo jeito. O tmux diz
// se já há terminal anexado: depois de o jamesd reiniciar, o mapa está vazio
// mas o Konsole de antes continua lá.
func (in *Interativo) garantirJanela(ctx context.Context, nome string) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.janelas == nil {
		in.janelas = map[string]func() bool{}
	}
	if viva := in.janelas[nome]; viva != nil && viva() {
		return
	}
	if clientes, err := in.tmux(ctx, "list-clients", "-t", nome); err == nil && len(bytes.TrimSpace(clientes)) > 0 {
		return
	}
	args := append(append([]string(nil), in.Terminal...), "tmux", "-L", socketDoTmux, "attach", "-t", nome)
	if viva, err := in.abrir(args); err == nil {
		in.janelas[nome] = viva
	}
}
