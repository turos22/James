package api

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

// O item de visão do system prompt instruía o modelo a analisar um print
// que nada produzia — o encanamento existia, mas nenhum caminho o
// alimentava. Agora que ver_tela existe, o prompt tem que nomear a
// ferramenta, senão continua sendo instrução sem referente.
func TestSystemPromptNomeiaVerTela(t *testing.T) {
	conteudo, err := os.ReadFile("../../prompts/sistema.md")
	if err != nil {
		t.Fatalf("erro ao ler o system prompt: %v", err)
	}

	texto := string(conteudo)
	if !strings.Contains(texto, "ver_tela") {
		t.Error("o system prompt não menciona ver_tela")
	}
	if !strings.Contains(texto, "manipular_interface, chame ver_tela") {
		t.Error("o system prompt não liga ver_tela a manipular_interface — a sequência é o que evita o palpite de coordenada")
	}
}

// Spec 2026-10-14 arquivos, seção 6. O prompt é a única coisa que diz ao modelo
// que criar, editar e apagar arquivo pede aprovação e que arquivo se olha pela
// ferramenta (com a máscara), não por cat.
func lerPrompt(t *testing.T) string {
	t.Helper()
	conteudo, err := os.ReadFile("../../prompts/sistema.md")
	if err != nil {
		t.Fatalf("erro ao ler o system prompt: %v", err)
	}
	return strings.ReplaceAll(string(conteudo), "\r\n", "\n")
}

func TestSystemPromptNomeiaAsFerramentasDeArquivo(t *testing.T) {
	texto := lerPrompt(t)

	for _, esperado := range []string{"arquivos", "alterar_arquivos", "revelar", "••••"} {
		if !strings.Contains(texto, esperado) {
			t.Errorf("o system prompt não menciona %q", esperado)
		}
	}
	if !strings.Contains(texto, "nunca cat") && !strings.Contains(texto, "não use cat") {
		t.Error("o system prompt não manda ler arquivo pela ferramenta em vez de cat/ls/find")
	}
}

func TestSystemPromptNaoMandaMaisCriarEEscreverSemPerguntar(t *testing.T) {
	texto := lerPrompt(t)

	if strings.Contains(texto, "criar, escrever, abrir") {
		t.Error("a regra 1 ainda manda criar e escrever sem perguntar: contradiz a aprovação dos arquivos")
	}
	if !strings.Contains(texto, "aprovação") {
		t.Error("o system prompt não diz que mexer em arquivo pede aprovação")
	}
}

func TestSystemPromptProibeGuardarConteudoDeArquivoNaMemoria(t *testing.T) {
	texto := lerPrompt(t)
	i := strings.Index(texto, "UMA FRASE, SUAS PALAVRAS")
	if i < 0 {
		t.Fatal("a regra de memória sumiu")
	}
	regra := texto[i:]
	if fim := strings.Index(regra, "\n11. "); fim > 0 {
		regra = regra[:fim]
	}
	if !strings.Contains(regra, "arquivos") {
		t.Error("a regra de memória não inclui a ferramenta arquivos na lista do que não vai para a memória")
	}
}

func TestSystemPromptTemAsRegrasNumeradasEmSequencia(t *testing.T) {
	texto := lerPrompt(t)

	for n := 1; n <= 12; n++ {
		if !strings.Contains(texto, "\n"+strconv.Itoa(n)+". ") {
			t.Errorf("falta a regra %d (renumeração errada?)", n)
		}
	}
	if strings.Contains(texto, "\n13. ") {
		t.Error("há uma regra 13 inesperada")
	}
}

// Spec 2026-10-15 memória e disco, D9, D10 e D21.
func regraDoPrompt(t *testing.T, titulo string) string {
	t.Helper()
	texto := lerPrompt(t)
	i := strings.Index(texto, titulo)
	if i < 0 {
		t.Fatalf("o prompt não tem a regra %q", titulo)
	}
	regra := texto[i:]
	if fim := strings.Index(regra[1:], "\n1"); fim > 0 {
		regra = regra[:fim+1]
	}
	if fim := strings.Index(regra, "\n\n"); fim > 0 {
		regra = regra[:fim]
	}
	// Espaço achatado: a quebra de linha do prompt não muda o sentido.
	return strings.Join(strings.Fields(regra), " ")
}

func TestSystemPromptMandaCorrigirAMemoria(t *testing.T) {
	regra := regraDoPrompt(t, "GUARDE O QUE DURA")
	for _, trecho := range []string{"substituir", "remover", "diga ao Arthur o que trocou"} {
		if !strings.Contains(regra, trecho) {
			t.Errorf("a regra de memória não diz %q:\n%s", trecho, regra)
		}
	}
	if strings.Contains(strings.Join(strings.Fields(lerPrompt(t)), " "), "o Arthur corrige o arquivo depois") {
		t.Error("o prompt ainda diz que o Arthur corrige a memória: agora quem corrige é o James")
	}
}

func TestSystemPromptEnsinaAGuardarLugares(t *testing.T) {
	regra := regraDoPrompt(t, "LUGARES")
	for _, trecho := range []string{"lugares", "arquivos buscar", "NA MESMA resposta", "anotei onde fica", "nunca o conteúdo", "substitua"} {
		if !strings.Contains(regra, trecho) {
			t.Errorf("a regra de lugares não diz %q:\n%s", trecho, regra)
		}
	}
}

func TestSystemPromptDizQuandoChamarOClaudeCode(t *testing.T) {
	regra := regraDoPrompt(t, "CLAUDE CODE")
	for _, trecho := range []string{"perguntar_ao_claude_code", "programar", "pergunta difícil", "não vê esta conversa", "pasta", "alguns minutos",
		"modo trabalho", "modo consulta", "[SPEC PRONTA:", "[PLANO PRONTO:", "NUNCA leia a spec nem o plano", "[ESPERANDO O ARTHUR]", "mesma pasta, modo trabalho"} {
		if !strings.Contains(regra, trecho) {
			t.Errorf("a regra do Claude Code não diz %q:\n%s", trecho, regra)
		}
	}
}
