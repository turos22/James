package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"james/internal/agente"
	"james/internal/armazenamento/postgres"
	"james/internal/ferramentas"
	"james/internal/memoria"
)

// Achado do aceite de 2026-10-26: com um cartão de aprovação aberto, o Arthur
// clicou em "Nova sessão" e depois em Aprovar, e o James travou. A goroutine
// que lê o WS repassava nova_sessao/mensagem por um canal SEM buffer para o
// laço que estava parado no turno esperando a aprovação: ela travava nesse
// envio e nunca lia o "aprovar" seguinte. A aprovação ficou "pendente" no
// banco até o jamesd ser morto. Reproduzido no navegador antes do conserto.
func TestWSAprovarAindaChegaDepoisDeNovaSessaoEMensagemNaFila(t *testing.T) {
	url := postgres.URLDoAmbiente()
	if url == "" {
		t.Skip("DATABASE_URL não definida; suba o docker compose e preencha o .env")
	}
	pool, err := postgres.Abrir(context.Background(), url)
	if err != nil {
		t.Fatalf("não consegui conectar: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := postgres.AplicarMigracoes(context.Background(), pool); err != nil {
		t.Fatal(err)
	}

	registro := ferramentas.NovoRegistro()
	tool := &ferramentaSempreExigeConfirmacao{}
	if err := registro.Registrar(tool); err != nil {
		t.Fatal(err)
	}
	s := &Servidor{
		Sessoes:    postgres.NovoSessaoRepositorio(pool),
		Mensagens:  postgres.NovoMensagemRepositorio(pool),
		Aprovacoes: postgres.NovoAprovacaoRepositorio(pool),
		Loop: &agente.Loop{
			Provider:     &providerChamaFerramentaUmaVez{Nome: "sempre_confirma"},
			Ferramentas:  registro,
			MaxIteracoes: 5,
		},
		Memoria:             memoria.Janela{OrcamentoTokens: 8000},
		SistemaPrompt:       "sistema de teste",
		Clientes:            NovoClientesHub(),
		AprovacoesPendentes: NovoRegistroAprovacoesPendentes(),
		TimeoutAprovacao:    3 * time.Second,
	}
	servidor := httptest.NewServer(s.Rotas())
	defer servidor.Close()

	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(servidor.URL, "http")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	if err := conn.WriteJSON(Envelope{Tipo: "mensagem", ID: "1", Dados: codificarDados(map[string]string{"texto": "faz algo"})}); err != nil {
		t.Fatal(err)
	}

	conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	var idAprovacao string
	for idAprovacao == "" {
		var recebido Envelope
		if err := conn.ReadJSON(&recebido); err != nil {
			t.Fatalf("erro ao ler do WS antes do cartão: %v", err)
		}
		if recebido.Tipo == "aprovacao_requerida" {
			var dados map[string]any
			if err := json.Unmarshal(recebido.Dados, &dados); err != nil {
				t.Fatal(err)
			}
			idAprovacao, _ = dados["id"].(string)
		}
	}

	// Com o cartão aberto: "Nova sessão" e mais uma mensagem, e SÓ DEPOIS o
	// aprovar. Duas na fila para o canal sem buffer não ter folga nenhuma.
	inicio := time.Now()
	for _, e := range []Envelope{
		{Tipo: "nova_sessao", ID: "2", Dados: codificarDados(map[string]string{})},
		{Tipo: "mensagem", ID: "3", Dados: codificarDados(map[string]string{"texto": "outra coisa"})},
		{Tipo: "aprovar", ID: idAprovacao, Dados: codificarDados(map[string]string{})},
	} {
		if err := conn.WriteJSON(e); err != nil {
			t.Fatal(err)
		}
	}

	prazo := time.Now().Add(s.TimeoutAprovacao + time.Second)
	for !tool.foiExecutada() && time.Now().Before(prazo) {
		time.Sleep(20 * time.Millisecond)
	}
	if !tool.foiExecutada() {
		t.Fatal("a ferramenta não executou: o aprovar ficou preso atrás da nova_sessao/mensagem na fila")
	}
	if d := time.Since(inicio); d >= s.TimeoutAprovacao {
		t.Errorf("levou %s, >= TimeoutAprovacao (%s): caiu no timeout em vez de aprovar", d, s.TimeoutAprovacao)
	}
}
