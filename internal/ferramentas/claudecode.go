package ferramentas

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// ClaudeCode roda o agente Claude Code headless e devolve ao modelo a
// resposta real. A versão anterior era fire-and-forget: abria uma janela e
// devolvia uma string fixa de confirmação, então o agente nunca sabia se a
// tarefa tinha dado certo (Anexo A #18).
type ClaudeCode struct {
	// Executor recebe o diretório de trabalho e os argumentos já montados, e
	// devolve a stdout crua do processo.
	Executor func(ctx context.Context, diretorio string, args []string) ([]byte, error)

	// Diretorio vem do config.toml e nunca é herdado do cwd do jamesd — sem
	// isso, o James mandaria o Claude Code editar o próprio código do James.
	Diretorio string

	Timeout time.Duration

	// Prompt vai com --append-system-prompt (prompts/claude_code.md, spec
	// 2026-10-15 D19). Vazio, a flag não vai.
	Prompt string

	// Permitidos e Negados viram --allowedTools/--disallowedTools como
	// Bash(<cmd>:*) (spec 2026-10-15, D24).
	Permitidos []string
	Negados    []string

	// AoVivo, quando não nil, mostra numa janela o que o Claude Code está
	// fazendo (spec 2026-10-15, D25). Só o executor de verdade escreve nela.
	AoVivo *JanelaAoVivo

	// Interativo, quando não nil, roda o CLI de verdade numa janela e
	// reaproveita a sessão aberta (spec 2026-10-15, D27). Tem precedência
	// sobre o modo sem janela.
	Interativo *Interativo

	// mu protege sessoesIniciadas: sessões diferentes despacham em paralelo, e
	// uma mesma sessão pode ter mais de uma chamada em voo.
	mu               sync.Mutex
	sessoesIniciadas map[string]bool
}

func (c *ClaudeCode) jaIniciou(sessaoID string) bool {
	if sessaoID == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sessoesIniciadas[sessaoID]
}

func (c *ClaudeCode) marcarIniciada(sessaoID string) {
	if sessaoID == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sessoesIniciadas == nil {
		c.sessoesIniciadas = make(map[string]bool)
	}
	c.sessoesIniciadas[sessaoID] = true
}

func NovoClaudeCode() *ClaudeCode {
	c := &ClaudeCode{}
	c.Executor = c.rodar
	return c
}

// resultadoClaudeCode é o recorte tipado da linha "result" do stream-json (e
// do JSON único do --output-format json, que os testes antigos ainda usam).
type resultadoClaudeCode struct {
	Result    string `json:"result"`
	IsError   bool   `json:"is_error"`
	SessionID string `json:"session_id"`
}

// rodar é o executor de verdade: lê a saída em fluxo (stream-json, um evento
// por linha) e, com a janela ao vivo ligada, escreve cada evento legível nela
// enquanto o Claude Code trabalha. Devolve a saída inteira para o Executar
// achar o resultado final.
func (c *ClaudeCode) rodar(ctx context.Context, diretorio string, args []string) ([]byte, error) {
	cmd := comandoClaude(ctx, diretorio, args)

	var stdout, stderr bytes.Buffer
	cmd.Stderr = &stderr
	tubo, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	leitor := bufio.NewReader(tubo)
	for {
		linha, errLeitura := leitor.ReadBytes('\n')
		stdout.Write(linha)
		if c.AoVivo != nil && len(bytes.TrimSpace(linha)) > 0 {
			c.AoVivo.Escrever(linhasLegiveis(linha))
		}
		if errLeitura != nil {
			break
		}
	}
	if err := cmd.Wait(); err != nil {
		return stdout.Bytes(), fmt.Errorf("%w: %s", err, stderr.String())
	}
	return stdout.Bytes(), nil
}

func (c *ClaudeCode) Declaracao() Declaracao {
	return Declaracao{
		Nome:      "perguntar_ao_claude_code",
		Descricao: "Usa o agente Claude Code pra interagir com o ambiente de desenvolvimento. Devolve a resposta do agente.",
		Parametros: map[string]Parametro{
			"instrucao": {Tipo: "string", Descricao: "instrução ou mensagem pro Claude Code"},
			"pasta":     {Tipo: "string", Descricao: "pasta do projeto, absoluta ou começando por ~; sem ela, a pasta de trabalho padrão"},
			"modo": {Tipo: "string", Descricao: "'trabalho' para criar ou melhorar código ou projeto (roda sem pedir permissões, no /modo-trabalho, " +
				"e para quando a spec ou o plano ficam prontos para o Arthur ler); 'consulta' (padrão) para dúvida, explicação ou achar problema em código"},
		},
		Obrigatorios: []string{"instrucao"},
	}
}

func (c *ClaudeCode) Nivel() Nivel { return NivelPerigoso }

// ConfirmacaoNecessaria implementa ExigeConfirmacao e devolve sempre true
// (decisão D10). Um spike mostrou que --permission-mode acceptEdits EXECUTA
// comando de shell em modo headless, sem recusa — a premissa contrária, que
// motivou a escolha original de acceptEdits, era falsa. Sem esta confirmação,
// o modelo teria pelo Claude Code um caminho indireto pra shell arbitrário,
// contornando o classificador e o gate que esta mesma fase construiu pro
// executar_comando_sistema.
//
// Sempre true, e não condicional aos args: a instrução é texto livre em
// linguagem natural, e não há como classificar com honestidade o que o Claude
// Code vai decidir fazer com ela.
//
// A única exceção (spec 2026-10-15, D16): pasta pedida inválida não pede, porque
// não há nada a aprovar e o Executar devolve o erro sem rodar nada. Sem pasta,
// continua sempre.
func (c *ClaudeCode) ConfirmacaoNecessaria(args map[string]any) bool {
	if _, err := modoDoPedido(args); err != nil {
		return false
	}
	if bruta, _ := args["pasta"].(string); strings.TrimSpace(bruta) == "" {
		return true
	}
	_, err := c.pastaDoPedido(args)
	return err == nil
}

// DescricaoDaConfirmacao implementa DescreveConfirmacao: onde e o quê.
func (c *ClaudeCode) DescricaoDaConfirmacao(args map[string]any) string {
	pasta, err := c.pastaDoPedido(args)
	if err != nil {
		return ""
	}
	instrucao, _ := args["instrucao"].(string)
	if r := []rune(instrucao); len(r) > larguraDaInstrucaoNoCartao {
		instrucao = string(r[:larguraDaInstrucaoNoCartao]) + "…"
	}
	if modo, _ := modoDoPedido(args); modo == modoTrabalho {
		return "pedir ao Claude Code (modo trabalho, sem pedir permissões), em " + pasta + ": " + instrucao
	}
	return "pedir ao Claude Code, em " + pasta + ": " + instrucao
}

const (
	modoTrabalho = "trabalho"
	modoConsulta = "consulta"
)

// modoDoPedido (spec 2026-10-15, D30): trabalho para criar ou melhorar código
// ou projeto; consulta (o padrão) para dúvida ou achar problema.
func modoDoPedido(args map[string]any) (string, error) {
	modo, _ := args["modo"].(string)
	switch modo {
	case "", modoConsulta:
		return modoConsulta, nil
	case modoTrabalho:
		return modoTrabalho, nil
	}
	return "", fmt.Errorf("modo %q desconhecido: use trabalho ou consulta", modo)
}

// idDaSessaoNoModo separa a conversa do trabalho da consulta na mesma pasta.
// A consulta mantém o id de antes, para as conversas já abertas continuarem.
func idDaSessaoNoModo(sessaoJames, pasta, modo string) string {
	if modo == modoTrabalho {
		return idDaSessao(sessaoJames, pasta+"\x00"+modoTrabalho)
	}
	return idDaSessao(sessaoJames, pasta)
}

const larguraDaInstrucaoNoCartao = 300

// pastaDoPedido é a pasta onde o Claude Code roda: a do pedido, ou a do
// config. A do pedido precisa existir, ser pasta e não ser o piso (raiz, home
// inteira, pasta de sistema): com acceptEdits, o Claude Code edita e roda
// comando onde estiver.
func (c *ClaudeCode) pastaDoPedido(args map[string]any) (string, error) {
	bruta, _ := args["pasta"].(string)
	if strings.TrimSpace(bruta) == "" {
		if c.Diretorio == "" {
			return "", fmt.Errorf("diretório de trabalho do Claude Code não configurado " +
				"(ferramentas.claude_code.diretorio no config.toml)")
		}
		return c.Diretorio, nil
	}
	pasta, err := ResolverCaminho(bruta)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(pasta)
	if err != nil {
		return "", fmt.Errorf("a pasta %s não existe", pasta)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s não é uma pasta", pasta)
	}
	if CaminhoProtegido(pasta) {
		return "", fmt.Errorf("não mando o Claude Code trabalhar em %s (raiz, home inteira ou pasta do sistema): diga a pasta do projeto", pasta)
	}
	return pasta, nil
}

func (c *ClaudeCode) Executar(ctx context.Context, args map[string]any) (string, error) {
	instrucao, ok := args["instrucao"].(string)
	if !ok || instrucao == "" {
		return "", fmt.Errorf("parâmetro instrucao ausente ou vazio")
	}
	pasta, err := c.pastaDoPedido(args)
	if err != nil {
		return "", err
	}
	modo, err := modoDoPedido(args)
	if err != nil {
		return "", err
	}
	if modo == modoTrabalho && c.Interativo == nil {
		return "", errors.New("o modo trabalho precisa da janela do Claude Code (tmux e Konsole), que não está disponível aqui")
	}

	ctxClaude := ctx
	if c.Timeout > 0 {
		var cancelar context.CancelFunc
		ctxClaude, cancelar = context.WithTimeout(ctx, c.Timeout)
		defer cancelar()
	}

	sessaoID := idDaSessaoNoModo(SessaoDo(ctx), pasta, modo)
	if c.Interativo != nil {
		// O interativo sempre precisa de um id; sem sessão do James, um id
		// por pasta e modo (os dois modos não podem dividir a conversa).
		idInterativo := sessaoID
		if idInterativo == "" {
			idInterativo = idDaSessaoNoModo("sem-sessao", pasta, modo)
		}
		resposta, err := c.Interativo.Perguntar(ctxClaude, c, pasta, modo, idInterativo, instrucao)
		if err != nil {
			return "", err
		}
		return cortarResposta(resposta), nil
	}
	linha := MontarArgs(instrucao, sessaoID, c.jaIniciou(sessaoID))
	if c.Prompt != "" {
		linha = append(linha, "--append-system-prompt", c.Prompt)
	}
	if len(c.Permitidos) > 0 {
		linha = append(linha, "--allowedTools", regrasDeBash(c.Permitidos))
	}
	if len(c.Negados) > 0 {
		linha = append(linha, "--disallowedTools", regrasDeBash(c.Negados))
	}
	if c.AoVivo != nil {
		if err := c.AoVivo.Comecar(pasta, instrucao, sessaoID); err != nil {
			slog.Warn("janela ao vivo do Claude Code falhou; seguindo sem ela", "erro", err)
		}
	}
	bruto, err := c.Executor(ctxClaude, pasta, linha)
	if errors.Is(ctxClaude.Err(), context.DeadlineExceeded) {
		return "", fmt.Errorf("Claude Code excedeu o tempo limite de %s e foi encerrado", c.Timeout)
	}
	if err != nil {
		return "", fmt.Errorf("erro ao rodar Claude Code: %w", err)
	}

	// Só no caminho de sucesso: se a primeira chamada morreu antes de a sessão
	// existir, a próxima precisa tentar criar de novo, não retomar uma sessão
	// que nunca existiu.
	c.marcarIniciada(sessaoID)

	res, err := resultadoDoStream(bruto)
	if err != nil {
		return "", err
	}
	if res.IsError {
		return "", fmt.Errorf("Claude Code reportou erro: %s", res.Result)
	}
	return cortarResposta(res.Result), nil
}

// regrasDeBash junta os comandos num valor só, separado por vírgula (medido:
// "Bash(git status:*),Bash(node:*)" funciona, inclusive com espaço no comando).
func regrasDeBash(comandos []string) string {
	regras := make([]string, len(comandos))
	for i, c := range comandos {
		regras[i] = "Bash(" + c + ":*)"
	}
	return strings.Join(regras, ",")
}

// maxCaracteresDaResposta: a resposta vai inteira ao modelo, ao banco e à
// janela de contexto (spec 2026-10-15, D22).
const maxCaracteresDaResposta = 8000

// cortarResposta corta por caractere, não por byte, e marca o corte.
func cortarResposta(texto string) string {
	r := []rune(texto)
	if len(r) <= maxCaracteresDaResposta {
		return texto
	}
	return string(r[:maxCaracteresDaResposta]) +
		fmt.Sprintf("\n[resposta do Claude Code cortada: %d caracteres]", len(r))
}

// variaveisQueSequestram são as variáveis de ambiente que apontariam o Claude
// Code pra outro provider em vez da assinatura Pro via OAuth. O script
// rodar_claude.ps1 fazia essa limpeza em PowerShell, onde nada era testado;
// aqui vira código com teste (Anexo A #17).
var variaveisQueSequestram = []string{
	"ANTHROPIC_BASE_URL=",
	"ANTHROPIC_API_KEY=",
	"ANTHROPIC_AUTH_TOKEN=",
}

// AmbienteSemAnthropic devolve o ambiente recebido sem as variáveis que
// sequestrariam a autenticação. Compara pelo prefixo com "=" pra não remover
// variável de nome parecido (ANTHROPIC_MODEL, por exemplo, sobrevive).
func AmbienteSemAnthropic(ambiente []string) []string {
	limpo := make([]string, 0, len(ambiente))
	for _, v := range ambiente {
		sequestra := false
		for _, proibida := range variaveisQueSequestram {
			if strings.HasPrefix(v, proibida) {
				sequestra = true
				break
			}
		}
		if !sequestra {
			limpo = append(limpo, v)
		}
	}
	return limpo
}

// AmbienteSemSegredos tira, além das ANTHROPIC_* que sequestram a autenticação,
// os segredos que o jamesd carrega do .env (security-review de 2026-12-27): o
// Claude Code, no modo trabalho, roda sem pedir permissões e leria o ambiente.
// Nomes do .env do James e qualquer variável com cara de segredo.
func AmbienteSemSegredos(ambiente []string) []string {
	limpo := make([]string, 0, len(ambiente))
	for _, v := range AmbienteSemAnthropic(ambiente) {
		nome, _, _ := strings.Cut(v, "=")
		if !nomeDeSegredo(nome) {
			limpo = append(limpo, v)
		}
	}
	return limpo
}

var segredosDoJames = map[string]bool{"DATABASE_URL": true, "POSTGRES_PASSWORD": true}

func nomeDeSegredo(nome string) bool {
	if segredosDoJames[nome] {
		return true
	}
	for _, sufixo := range []string{"_API_KEY", "_KEY", "_TOKEN", "_SECRET", "_PASSWORD"} {
		if strings.HasSuffix(nome, sufixo) {
			return true
		}
	}
	return false
}

// comandoClaude monta o processo do claude na pasta, com o ambiente limpo.
func comandoClaude(ctx context.Context, diretorio string, args []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "claude", args...)
	cmd.Dir = diretorio
	cmd.Env = AmbienteSemSegredos(os.Environ())
	return cmd
}

// MontarArgs monta a linha de comando do Claude Code headless. sessaoID vazio
// omite as flags de sessão. retomar escolhe entre --session-id (primeira
// chamada, cria a sessão) e --resume (chamadas seguintes, continuam nela) —
// verificado por execução real (spike da Task 13): reusar --session-id no
// mesmo id dá erro "Session ID already in use", e --resume no mesmo id
// preserva o contexto.
func MontarArgs(instrucao, sessaoID string, retomar bool) []string {
	args := []string{
		"-p", instrucao,
		// stream-json (um evento por linha) é o que alimenta a janela ao vivo;
		// --verbose é obrigatório com ele no modo -p.
		"--output-format", "stream-json", "--verbose",
		"--permission-mode", "acceptEdits",
	}
	if sessaoID == "" {
		return args
	}
	if retomar {
		return append(args, "--resume", sessaoID)
	}
	return append(args, "--session-id", sessaoID)
}

// espacoDasSessoes é o namespace dos ids de sessão do Claude Code (UUID v5).
var espacoDasSessoes = uuid.NewSHA1(uuid.NameSpaceURL, []byte("james/perguntar_ao_claude_code"))

// idDaSessao deriva o id da sessão do Claude Code de (sessão do James, pasta)
// (spec 2026-10-15, D18). O Claude Code guarda a conversa por pasta de
// trabalho: na mesma pasta o contexto continua, em outra começa do zero. O NUL
// separa os campos, então ("s", "x/p") e ("sx", "/p") não colidem.
func idDaSessao(sessaoJames, pasta string) string {
	if sessaoJames == "" {
		return ""
	}
	return uuid.NewSHA1(espacoDasSessoes, []byte(sessaoJames+"\x00"+pasta)).String()
}
