package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"

	"james/internal/agente"
	"james/internal/agente/anthropic"
	"james/internal/agente/gemini"
	"james/internal/config"
	"james/internal/ferramentas"
	"james/internal/memoria"
	"james/internal/voz"
)

// construirComandoSistema aplica timeout e limite de saída vindos do
// config.toml na ferramenta de terminal. Extraída de executar() pro teste
// poder verificar a injeção sem subir o jamesd inteiro — mesmo motivo de
// resolverIPTailscale, em tailscale.go: executar() abre Postgres de verdade,
// usa caminho relativo pra config.toml/.env, e termina bloqueada num canal
// que só retorna quando o servidor cai.
func construirComandoSistema(cfg *config.Config) *ferramentas.ComandoSistema {
	c := ferramentas.NovoComandoSistema()
	c.Timeout = time.Duration(cfg.TerminalTimeoutSegundos) * time.Second
	c.MaxBytesSaida = cfg.TerminalMaxBytesSaida
	return c
}

// registrarTerminal registra executar_comando_sistema só onde a plataforma
// tem denylist própria (ferramentas.TerminalSuportado). Recebe o booleano
// por parâmetro pro teste cobrir os dois lados em qualquer sistema.
func registrarTerminal(registro ferramentas.Registro, cfg *config.Config, suportado bool) error {
	if !suportado {
		slog.Warn("terminal desligado nesta plataforma: sem denylist própria")
		return nil
	}
	return registro.Registrar(construirComandoSistema(cfg))
}

// registrarArquivos registra arquivos e alterar_arquivos (spec 2026-10-14
// arquivos) só onde a plataforma suporta (ferramentas.ArquivosSuportado).
// segredos é o MESMO SegredosLidos que o salvar_na_memoria recebe: é assim que
// um valor revelado de um .env fica barrado na memória.
func registrarArquivos(registro ferramentas.Registro, segredos *ferramentas.SegredosLidos, suportado bool) error {
	if !suportado {
		slog.Warn("ferramentas de arquivo desligadas nesta plataforma")
		return nil
	}
	if err := registro.Registrar(ferramentas.NovoArquivos(segredos)); err != nil {
		return fmt.Errorf("registrar arquivos: %w", err)
	}
	if err := registro.Registrar(ferramentas.NovoAlterarArquivos()); err != nil {
		return fmt.Errorf("registrar alterar_arquivos: %w", err)
	}
	return nil
}

// ajustarPromptParaPlataforma acrescenta ao prompt o que a plataforma não tem.
// Sem as ferramentas de arquivo (Windows), a regra 6 mandaria o modelo chamar
// uma ferramenta que não existe e proibiria cat/ls/find pelo terminal.
func ajustarPromptParaPlataforma(prompt string, arquivosSuportado bool) string {
	if arquivosSuportado {
		return prompt
	}
	return prompt + "\n\nNESTA MÁQUINA as ferramentas arquivos e alterar_arquivos NÃO existem: " +
		"ignore a regra 6 e use o terminal para olhar e alterar arquivos."
}

// registrarMemoria registra salvar_na_memoria ligada ao MESMO SegredosLidos de
// registrarArquivos: sem essa ligação, a trava que barra o valor revelado de um
// .env na memória não existiria. Função à parte para o teste cobrir a fiação
// de verdade, já que o main não dá para rodar em teste.
func registrarMemoria(registro ferramentas.Registro, vault *memoria.Vault, segredos *ferramentas.SegredosLidos) error {
	salvar := ferramentas.NovoSalvarNaMemoria(vault)
	salvar.Segredos = segredos
	if err := registro.Registrar(salvar); err != nil {
		return fmt.Errorf("registrar salvar_na_memoria: %w", err)
	}
	return nil
}

// construirBusca aplica timeout e limite de resultados vindos do config.toml
// na ferramenta de busca — mesmo motivo de construirComandoSistema: nunca o
// cliente HTTP default sem timeout, e nunca a ferramenta funcionando "quase
// certo" (sem limite) sem que um teste acuse.
func construirBusca(cfg *config.Config) *ferramentas.Busca {
	b := ferramentas.NovaBusca(cfg.TavilyAPIKey,
		time.Duration(cfg.BuscaTimeoutSegundos)*time.Second)
	b.MaxResultados = cfg.BuscaMaxResultados
	return b
}

// construirClaudeCode aplica diretório e timeout vindos do config.toml.
// Diretorio nunca é herdado do cwd do jamesd — sem isso, o James poderia
// mandar o Claude Code editar o próprio código-fonte do James (decisão D6).
// prompt é o de prompts/claude_code.md (lerPromptDoClaudeCode).
func construirClaudeCode(cfg *config.Config, prompt string) *ferramentas.ClaudeCode {
	return construirClaudeCodeCom(cfg, prompt, exec.LookPath)
}

// construirClaudeCodeCom recebe quem procura programas no PATH (os testes não
// dependem do tmux e do Konsole da máquina).
func construirClaudeCodeCom(cfg *config.Config, prompt string, procurar func(string) (string, error)) *ferramentas.ClaudeCode {
	c := ferramentas.NovoClaudeCode()
	c.Diretorio = cfg.ClaudeCodeDiretorio
	c.Timeout = time.Duration(cfg.ClaudeCodeTimeoutSegundos) * time.Second
	c.Prompt = prompt
	c.Permitidos = cfg.ClaudeCodeComandosPermitidos
	c.Negados = cfg.ClaudeCodeComandosNegados
	if cfg.ClaudeCodeJanelaAoVivo {
		// O CLI de verdade numa janela (D27); sem tmux ou Konsole, o modo sem
		// janela com o log formatado (D25).
		if _, err := procurar("konsole"); err == nil {
			c.Interativo = ferramentas.NovoInterativo(".executar/claude-code",
				[]string{"konsole", "-p", "tabtitle=Claude Code (James)", "-e"}, procurar)
		}
		if c.Interativo == nil {
			c.AoVivo = ferramentas.NovaJanelaAoVivo(".executar/claude-code.log", terminalAoVivo(procurar))
		}
	}
	return c
}

// terminalAoVivo é a janela que acompanha o log do Claude Code: o Konsole, se
// existir (o Arthur usa KDE). Sem ele, nil: fica só o log. -n 60 mostra o fim
// do que já aconteceu ao abrir; -F segue o arquivo mesmo se ele for recriado.
func terminalAoVivo(procurar func(string) (string, error)) []string {
	if _, err := procurar("konsole"); err != nil {
		return nil
	}
	return []string{"konsole", "-p", "tabtitle=Claude Code (James)", "-e", "tail", "-n", "60", "-F"}
}

// lerPromptDoClaudeCode lê o prompt próprio do Claude Code (spec 2026-10-15,
// D19). Sem o arquivo, o jamesd sobe mesmo assim, com aviso: a ferramenta
// funciona, só responde no formato padrão do Claude Code.
func lerPromptDoClaudeCode(caminho string) string {
	bruto, err := os.ReadFile(caminho)
	if err != nil {
		slog.Warn("prompt do Claude Code não lido; a ferramenta roda sem ele", "arquivo", caminho, "erro", err)
		return ""
	}
	return strings.TrimSpace(string(bruto))
}

// construirProvedor escolhe quem responde pelo [agente] provedor do
// config.toml. Extraída de executar() pelo mesmo motivo das outras (abrir
// Postgres de verdade e bloquear num canal): assim dá pra testar a escolha.
func construirProvedor(ctx context.Context, cfg *config.Config) (agente.Provider, error) {
	switch cfg.Provedor {
	case "anthropic":
		return anthropic.Novo(cfg.ClaudeAPIKey, cfg.Modelo), nil
	case "gemini":
		p, err := gemini.Novo(ctx, cfg.GeminiAPIKey, cfg.Modelo)
		if err != nil {
			return nil, fmt.Errorf("gemini: %w", err)
		}
		return p, nil
	default:
		return nil, fmt.Errorf("provedor %q desconhecido", cfg.Provedor)
	}
}

// construirSintetizador escolhe quem sintetiza a resposta do turno de texto
// pelo [voz] motor do config.toml. Extraída de executar() pelo mesmo motivo
// das outras: testar a escolha sem subir o jamesd inteiro.
func construirSintetizador(cfg *config.Config, diretorioAudio string) (*voz.Sintetizador, error) {
	switch cfg.MotorVoz {
	case "piper":
		return voz.NovoSintetizadorPiper(diretorioAudio, cfg.TTSURL), nil
	case "edge":
		return voz.NovoSintetizador(diretorioAudio), nil
	default:
		return nil, fmt.Errorf("motor de voz %q desconhecido", cfg.MotorVoz)
	}
}
