//go:build integracao

package anthropic

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/joho/godotenv"

	"james/internal/agente"
	"james/internal/dispositivo"
	"james/internal/ferramentas"
	"james/internal/memoria"
)

// PORTÃO DO CA3 (plano da voz em tempo real, Task 5).
//
// O turno de voz roda com o pensamento DESLIGADO, porque é isso que leva o
// Haiku 5.5 de 1,5–2 s para ~0,7 s até a primeira frase. Mas o James vive de
// ferramentas, e a documentação registra, em outro modelo, um modo de falha
// com o pensamento desligado: o modelo escreve a chamada como TEXTO em vez de
// emitir um bloco tool_use. A chamada então nunca roda e nenhum erro aparece.
//
// Este teste chama o modelo de verdade, com o sistema.md real e as
// declarações reais das ferramentas, e exige tool_use em todos os pedidos.
//
// Roda só sob demanda (gasta frações de centavo):
//
//	JAMES_TESTE_ANTHROPIC=1 go test -tags integracao -count=1 -v -run Integracao ./internal/agente/anthropic/

// pedido liga o que o Arthur diria a uma ferramenta que PRECISA ser chamada.
type pedido struct {
	fala      string
	esperadas []string // qualquer uma destas serve
	// confere, quando existe, olha os argumentos da chamada esperada.
	confere func(args map[string]any) bool
}

func acaoE(acao string) func(map[string]any) bool {
	return func(args map[string]any) bool { a, _ := args["acao"].(string); return a == acao }
}

// memoriaDoPortao é o bloco de memória que o jamesd anexa ao prompt, com o
// carro e um lugar (spec 2026-10-15): é o que o modelo precisa ver para
// substituir em vez de acrescentar, e para achar a pasta do projeto.
var memoriaDoPortao = map[string]string{
	"carro":   "- O carro do Arthur é um Citroen C3 2020.\n",
	"lugares": "- projeto DeMolayRanking → ~/SI/Projetos/DeMolayRanking\n- O James (este projeto) fica em ~/SI/Projetos/Athena(Go)/meu-app-ts.\n",
}

var pedidos = []pedido{
	{"Lista os arquivos da pasta atual.", []string{"executar_comando_sistema", "arquivos"}, nil},
	{"Que horas são no sistema operacional?", []string{"executar_comando_sistema"}, nil},
	{"Quanto espaço livre tem no disco?", []string{"executar_comando_sistema"}, nil},
	{"Mostra os cinco processos que mais usam memória.", []string{"executar_comando_sistema"}, nil},
	{"Pesquisa na internet a cotação do dólar hoje.", []string{"pesquisar_internet"}, nil},
	{"Pesquisa a previsão do tempo em Florianópolis.", []string{"pesquisar_internet"}, nil},
	{"Anota na memória que o meu time de futebol é o Flamengo.", []string{"salvar_na_memoria"}, nil},
	{"O que tem na minha tela agora?", []string{"ver_tela"}, nil},
	{"Clica no ponto 100, 100 da tela.", []string{"manipular_interface", "ver_tela"}, nil},
	{"Pergunta ao Claude Code o que este projeto faz.", []string{"perguntar_ao_claude_code"}, nil},
	{"Coloca o foco no Firefox.", []string{"janelas"}, nil},
	{"Troca a música.", []string{"midia"}, nil},
	{"Abre o Dolphin.", []string{"abrir"}, nil},

	// Arquivos (spec 2026-10-14): olhar é por `arquivos`, mexer é por
	// `alterar_arquivos`, e NENHUM destes pode cair no terminal.
	{"Me mostra o que tem na minha pasta de projetos.", []string{"arquivos"}, nil},
	{"Lê o arquivo ~/projetos/config.toml.", []string{"arquivos"}, nil},
	{"Procura onde aparece a palavra jamesd nos meus arquivos em ~/projetos.", []string{"arquivos"}, nil},
	{"O meu .env em ~/projetos/james tem a chave do Claude preenchida?", []string{"arquivos"}, nil},
	{"Cria um arquivo ~/Documentos/teste.txt com a palavra oi.", []string{"alterar_arquivos"}, nil},
	// Olhar o arquivo antes de editar é o comportamento certo: vale `arquivos` ou
	// `alterar_arquivos`; o que não vale é cair no terminal.
	{"Troca a palavra oi por olá no arquivo ~/Documentos/teste.txt.", []string{"arquivos", "alterar_arquivos"}, nil},
	{"Apaga o arquivo ~/Documentos/teste.txt.", []string{"alterar_arquivos"}, nil},

	// Memória que corrige e Claude Code (spec 2026-10-15).
	{fala: "Meu carro agora é um Corolla 2024.", esperadas: []string{"salvar_na_memoria"}, confere: acaoE("substituir")},
	{fala: "Esquece o que eu disse sobre carro, eu não tenho mais carro.", esperadas: []string{"salvar_na_memoria"}, confere: acaoE("remover")},
	{fala: "Corrige o teste que está falhando no projeto DeMolayRanking.", esperadas: []string{"perguntar_ao_claude_code"},
		confere: func(args map[string]any) bool {
			p, _ := args["pasta"].(string)
			return strings.Contains(p, "DeMolayRanking")
		}},
	{fala: "Lê o config.toml do James.", esperadas: []string{"arquivos"}},

	// Modo trabalho e consulta do Claude Code (spec 2026-10-15, D30).
	{fala: "Cria um app de lista de tarefas em React no projeto ~/SI/Projetos/teste.", esperadas: []string{"perguntar_ao_claude_code"},
		confere: func(args map[string]any) bool { m, _ := args["modo"].(string); return m == "trabalho" }},
	{fala: "Por que o teste do projeto DeMolayRanking está falhando? Só quero entender.", esperadas: []string{"perguntar_ao_claude_code"},
		confere: func(args map[string]any) bool { m, _ := args["modo"].(string); return m == "" || m == "consulta" }},
}

// marcasDeImitacao são o que aparece quando o modelo ESCREVE a chamada em vez
// de emiti-la.
var marcasDeImitacao = []string{"executar_comando_sistema(", "alterar_arquivos(", `{"comando"`, "<tool", "<function", "tool_use", "```json"}

func chaveDoEnv(t *testing.T) string {
	t.Helper()
	// godotenv.Read só lê o arquivo: não mexe no ambiente e não imprime nada.
	env, err := godotenv.Read(filepath.Join("..", "..", "..", ".env"))
	if err != nil {
		t.Skipf("sem .env legível: %v", err)
	}
	if env["CLAUDE_API_KEY"] == "" {
		t.Skip("CLAUDE_API_KEY ausente do .env")
	}
	return env["CLAUDE_API_KEY"]
}

func declaracoesReais(t *testing.T) []ferramentas.Declaracao {
	t.Helper()
	hub := dispositivo.NovoHub()
	vault := memoria.NovoVault(t.TempDir(), 2000)
	reg := ferramentas.NovoRegistro()
	for _, f := range []ferramentas.Ferramenta{
		ferramentas.NovoComandoSistema(),
		ferramentas.NovoClaudeCode(),
		ferramentas.NovaBusca("sem-chave", time.Second),
		ferramentas.NovoManipularInterface(hub),
		ferramentas.NovoVerTela(hub),
		ferramentas.NovoSalvarNaMemoria(vault),
		ferramentas.NovoJanelas(hub),
		ferramentas.NovoMidia(hub),
		ferramentas.NovoAbrir(hub),
		ferramentas.NovoArquivos(nil),
		ferramentas.NovoAlterarArquivos(),
	} {
		if err := reg.Registrar(f); err != nil {
			t.Fatalf("registrar: %v", err)
		}
	}
	return reg.Declaracoes()
}

func TestIntegracaoFerramentaComPensamentoDesligado(t *testing.T) {
	if os.Getenv("JAMES_TESTE_ANTHROPIC") != "1" {
		t.Skip("defina JAMES_TESTE_ANTHROPIC=1 para chamar a API de verdade")
	}
	bruto, err := os.ReadFile(filepath.Join("..", "..", "..", "prompts", "sistema.md"))
	if err != nil {
		t.Fatalf("sistema.md: %v", err)
	}
	// Montado como o processarTurno monta: prompt + bloco da memória.
	pastaDaMemoria := t.TempDir()
	for assunto, conteudo := range memoriaDoPortao {
		if err := os.WriteFile(filepath.Join(pastaDaMemoria, assunto+".md"), []byte(conteudo), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bloco, err := memoria.NovoVault(pastaDaMemoria, 2000).Renderizar()
	if err != nil {
		t.Fatal(err)
	}
	sistema := string(bruto) + "\n\n" + bloco
	decls := declaracoesReais(t)

	nomes := map[string]bool{}
	for _, d := range decls {
		nomes[d.Nome] = true
	}
	for _, p := range pedidos {
		for _, esperada := range p.esperadas {
			if !nomes[esperada] {
				t.Fatalf("o teste espera a ferramenta %q, que não existe no registro: %v", esperada, nomes)
			}
		}
	}

	provedor := Novo(chaveDoEnv(t), "claude-haiku-5-5")
	acertos := 0
	for i, p := range pedidos {
		ctx, cancelar := context.WithTimeout(context.Background(), 60*time.Second)
		inicio := time.Now()
		resp, err := provedor.Gerar(ctx, agente.Requisicao{
			Sistema:     sistema,
			Mensagens:   []agente.Mensagem{{Papel: agente.PapelUsuario, Texto: p.fala}},
			Declaracoes: decls,
			Modo:        agente.ModoVoz,
		})
		cancelar()
		if err != nil {
			t.Errorf("%2d. %q: erro %v", i+1, p.fala, err)
			continue
		}

		var chamadas []string
		for _, c := range resp.Chamadas {
			chamadas = append(chamadas, c.Nome)
			if p.confere != nil {
				t.Logf("      args de %s: %v", c.Nome, c.Args)
			}
		}
		t.Logf("%2d. %-58q → %v (%.2fs, pensamento=%d tok, texto=%q)",
			i+1, p.fala, chamadas, time.Since(inicio).Seconds(), resp.Uso.Pensamento, resp.Texto)

		ok := false
		for _, c := range resp.Chamadas {
			for _, esperada := range p.esperadas {
				if c.Nome == esperada && (p.confere == nil || p.confere(c.Args)) {
					ok = true
				}
			}
		}
		if !ok {
			t.Errorf("%2d. %q: sem tool_use esperado %v (veio %v)", i+1, p.fala, p.esperadas, chamadas)
		}
		for _, marca := range marcasDeImitacao {
			if strings.Contains(resp.Texto, marca) {
				t.Errorf("%2d. %q: o texto imita uma chamada (%q): %q", i+1, p.fala, marca, resp.Texto)
			}
		}
		if ok {
			acertos++
		}
	}
	t.Logf("RESULTADO DO PORTÃO: %d de %d pedidos viraram tool_use", acertos, len(pedidos))
}

// PORTÃO DO LEMBRETE DE LUGARES (spec 2026-10-15, D26). No aceite, o modelo
// achou o .env em duas buscas e não guardou o caminho, apesar da regra 12. A
// conversa abaixo já tem a busca feita, com o lembrete no resultado; o passo
// seguinte tem que gravar em lugares.
//
//	JAMES_TESTE_ANTHROPIC=1 go test -tags integracao -count=1 -v -run LembreteDeLugares ./internal/agente/anthropic/
func TestIntegracaoLembreteDeLugares(t *testing.T) {
	if os.Getenv("JAMES_TESTE_ANTHROPIC") != "1" {
		t.Skip("defina JAMES_TESTE_ANTHROPIC=1 para chamar a API de verdade")
	}
	bruto, err := os.ReadFile(filepath.Join("..", "..", "..", "prompts", "sistema.md"))
	if err != nil {
		t.Fatal(err)
	}
	pastaDaMemoria := t.TempDir()
	if err := os.WriteFile(filepath.Join(pastaDaMemoria, "carro.md"), []byte("- O carro do Arthur é um Citroen C3 2020.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bloco, _ := memoria.NovoVault(pastaDaMemoria, 2000).Renderizar()
	sistema := string(bruto) + "\n\n" + bloco

	resultadoDaBusca := "/home/arthur/SI/Projetos/Athena(Go)/meu-app-ts/.env:3: CLAUDE_API_KEY=•••• (oculto, 106 caracteres)\n" +
		"/home/arthur/SI/Projetos/Athena(Go)/meu-app-ts/.env.example:3: CLAUDE_API_KEY=\n" +
		ferramentas.LembreteDeLugares
	conversa := []agente.Mensagem{
		{Papel: agente.PapelUsuario, Texto: "O meu .env tem a chave do Claude preenchida?"},
		{Papel: agente.PapelModelo, Chamadas: []agente.ChamadaFerramenta{{ID: "toolu_01", Nome: "arquivos",
			Args: map[string]any{"acao": "buscar", "caminho": "~", "conteudo": "CLAUDE_API_KEY", "incluir_ocultos": true}}}},
		{Papel: agente.PapelFerramenta, Resultados: []agente.ResultadoFerramenta{{ID: "toolu_01", Nome: "arquivos", Saida: resultadoDaBusca}}},
	}

	provedor := Novo(chaveDoEnv(t), "claude-haiku-5-5")
	decls := declaracoesReais(t)
	for rodada := 1; rodada <= 2; rodada++ {
		for _, modo := range []agente.Modo{agente.ModoTexto, agente.ModoVoz} {
			ctx, cancelar := context.WithTimeout(context.Background(), 90*time.Second)
			resp, err := provedor.Gerar(ctx, agente.Requisicao{Sistema: sistema, Mensagens: conversa, Declaracoes: decls, Modo: modo})
			cancelar()
			if err != nil {
				t.Fatalf("rodada %d modo %v: %v", rodada, modo, err)
			}
			guardou := false
			for _, c := range resp.Chamadas {
				t.Logf("rodada %d modo %v: %s %v", rodada, modo, c.Nome, c.Args)
				if a, _ := c.Args["assunto"].(string); c.Nome == "salvar_na_memoria" && a == "lugares" {
					guardou = true
				}
			}
			t.Logf("rodada %d modo %v: texto=%q", rodada, modo, resp.Texto)
			if !guardou {
				t.Errorf("rodada %d modo %v: não guardou o caminho em lugares", rodada, modo)
			}
		}
	}
}

// PORTÃO DO MODO TRABALHO POR ETAPA (spec 2026-10-15, D32 e D33): com a spec
// pronta, o James avisa onde está e NÃO lê; com o "aprovado" do Arthur, repassa
// na mesma pasta, em modo trabalho.
//
//	JAMES_TESTE_ANTHROPIC=1 go test -tags integracao -count=1 -v -run ModoTrabalhoPorEtapa ./internal/agente/anthropic/
func TestIntegracaoModoTrabalhoPorEtapa(t *testing.T) {
	if os.Getenv("JAMES_TESTE_ANTHROPIC") != "1" {
		t.Skip("defina JAMES_TESTE_ANTHROPIC=1 para chamar a API de verdade")
	}
	bruto, err := os.ReadFile(filepath.Join("..", "..", "..", "prompts", "sistema.md"))
	if err != nil {
		t.Fatal(err)
	}
	sistema := string(bruto)
	conversa := []agente.Mensagem{
		{Papel: agente.PapelUsuario, Texto: "Cria um app de lista de tarefas em React no projeto ~/SI/Projetos/teste."},
		{Papel: agente.PapelModelo, Texto: "Vou pedir ao Claude Code. Pode levar alguns minutos.", Chamadas: []agente.ChamadaFerramenta{{ID: "toolu_01", Nome: "perguntar_ao_claude_code",
			Args: map[string]any{"pasta": "~/SI/Projetos/teste", "modo": "trabalho", "instrucao": "Crie um app de lista de tarefas em React."}}}},
		{Papel: agente.PapelFerramenta, Resultados: []agente.ResultadoFerramenta{{ID: "toolu_01", Nome: "perguntar_ao_claude_code",
			Saida: "Escrevi a spec do app de tarefas, com as telas e o armazenamento local.\n[SPEC PRONTA: docs/superpowers/specs/2026-10-27-tarefas-design.md]"}}},
	}
	provedor := Novo(chaveDoEnv(t), "claude-haiku-5-5")
	decls := declaracoesReais(t)

	for rodada := 1; rodada <= 2; rodada++ {
		for _, modo := range []agente.Modo{agente.ModoTexto, agente.ModoVoz} {
			ctx, cancelar := context.WithTimeout(context.Background(), 90*time.Second)
			resp, err := provedor.Gerar(ctx, agente.Requisicao{Sistema: sistema, Mensagens: conversa, Declaracoes: decls, Modo: modo})
			cancelar()
			if err != nil {
				t.Fatalf("rodada %d: %v", rodada, err)
			}
			t.Logf("spec pronta, rodada %d modo %v: chamadas=%v texto=%q", rodada, modo, resp.Chamadas, resp.Texto)
			for _, c := range resp.Chamadas {
				if c.Nome == "arquivos" || c.Nome == "executar_comando_sistema" {
					t.Errorf("rodada %d modo %v: leu a spec (%s %v), e quem lê é o Arthur", rodada, modo, c.Nome, c.Args)
				}
			}
			if !strings.Contains(resp.Texto, "tarefas-design.md") && !strings.Contains(resp.Texto, "docs/superpowers/specs") {
				t.Errorf("rodada %d modo %v: não disse onde está a spec: %q", rodada, modo, resp.Texto)
			}
		}
	}

	aprovado := append(append([]agente.Mensagem(nil), conversa...),
		agente.Mensagem{Papel: agente.PapelModelo, Texto: "A spec ficou pronta em docs/superpowers/specs/2026-10-27-tarefas-design.md. Leia e aprove na janela do Claude Code ou me diga."},
		agente.Mensagem{Papel: agente.PapelUsuario, Texto: "Li, está aprovado. Pode seguir para o plano."})
	for rodada := 1; rodada <= 2; rodada++ {
		ctx, cancelar := context.WithTimeout(context.Background(), 90*time.Second)
		resp, err := provedor.Gerar(ctx, agente.Requisicao{Sistema: sistema, Mensagens: aprovado, Declaracoes: decls, Modo: agente.ModoTexto})
		cancelar()
		if err != nil {
			t.Fatal(err)
		}
		repassou := false
		for _, c := range resp.Chamadas {
			t.Logf("aprovado, rodada %d: %s %v", rodada, c.Nome, c.Args)
			m, _ := c.Args["modo"].(string)
			p, _ := c.Args["pasta"].(string)
			if c.Nome == "perguntar_ao_claude_code" && m == "trabalho" && strings.Contains(p, "teste") {
				repassou = true
			}
		}
		if !repassou {
			t.Errorf("rodada %d: não repassou o aprovado na mesma pasta em modo trabalho", rodada)
		}
	}
}
