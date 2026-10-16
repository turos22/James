package ferramentas

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"james/internal/higiene"
)

// vaultMemoria é o subconjunto de memoria.Vault que esta ferramenta precisa.
// Definido localmente, em vez de importar o tipo concreto, porque
// internal/memoria já importa internal/agente (pra Janela.Montar calcular
// custo sobre agente.Mensagem), e internal/agente importa internal/ferramentas
// (pro contrato Ferramenta) — importar memoria.Vault aqui fecharia o ciclo
// ferramentas → memoria → agente → ferramentas. *memoria.Vault satisfaz esta
// interface por tipagem estrutural, sem o pacote ferramentas nunca importar
// memoria: quem monta o Servidor (Task 11, cmd/jamesd/main.go) já importa os
// dois e passa um *memoria.Vault aqui.
type vaultMemoria interface {
	Acrescentar(assunto, texto string) error
	Substituir(assunto, antigo, novo string) (int, error)
	Remover(assunto, antigo string) (int, error)
	Assuntos() ([]string, error)
	Slug(assunto string) string
}

// jaExiste reconhece o memoria.ErrJaExiste pelo método, sem importar memoria.
func jaExiste(err error) bool {
	var je interface{ JaExiste() bool }
	return errors.As(err, &je) && je.JaExiste()
}

// SalvarNaMemoria é o único caminho de escrita na memória durável do James.
//
// NivelSeguro: escrever no próprio vault não executa nada, não controla a
// máquina e não sai do diretório de memória (o Vault concreto garante isso
// via ResolverCaminho). Não passa pelo gate de confirmação da Fase 3 — pedir
// aprovação pra cada fato guardado transformaria a memória em fricção e ela
// deixaria de ser usada.
type SalvarNaMemoria struct {
	Vault vaultMemoria

	// Segredos, quando não nil, recusa a nota que contenha um valor que o
	// Arthur mandou revelar de um arquivo secreto (spec 2026-10-14 arquivos,
	// D11). Interface local, como vaultMemoria: ferramentas não importa o
	// que não precisa.
	Segredos interface{ Contem(texto string) bool }
}

func NovoSalvarNaMemoria(v vaultMemoria) *SalvarNaMemoria {
	return &SalvarNaMemoria{Vault: v}
}

func (s *SalvarNaMemoria) Declaracao() Declaracao {
	descricao := "Guarda, corrige ou apaga um fato durável sobre o Arthur na sua memória, para você lembrar " +
		"em conversas futuras — ela sobrevive ao fim desta conversa. Use para preferência, " +
		"decisão, fato pessoal, estado de projeto ou onde algo fica no disco. Não use para trivialidade, e nunca " +
		"copie saída bruta de outra ferramenta: escreva a conclusão com suas palavras, curto. " +
		"acao 'acrescentar' (padrão) guarda um fato novo. Fato que MUDOU (trocou de carro, de emprego, " +
		"o projeto mudou de fase): use 'substituir', com antigo = a linha que está na memória e texto = o fato novo. " +
		"Fato errado ou que deixou de valer: 'remover', com antigo = a linha. Depois de substituir ou remover, " +
		"diga ao Arthur o que trocou."

	// A lista de assuntos existentes é o que impede o modelo de inventar
	// arquivo novo a cada chamada em vez de acrescentar num que já existe.
	if assuntos, err := s.Vault.Assuntos(); err == nil && len(assuntos) > 0 {
		descricao += " Assuntos que já existem, prefira um deles: " + strings.Join(assuntos, ", ") + "."
	}

	return Declaracao{
		Nome:      "salvar_na_memoria",
		Descricao: descricao,
		Parametros: map[string]Parametro{
			"acao":    {Tipo: "string", Descricao: "'acrescentar' (padrão), 'substituir' ou 'remover'"},
			"assunto": {Tipo: "string", Descricao: "tema curto da nota, minúsculas e sem acento (ex: preferencias-de-codigo)"},
			"texto":   {Tipo: "string", Descricao: "para acrescentar e substituir: o fato, em uma frase"},
			"antigo":  {Tipo: "string", Descricao: "para substituir e remover: a linha que está na memória, como aparece nela"},
		},
		Obrigatorios: []string{"assunto"},
	}
}

func (s *SalvarNaMemoria) Nivel() Nivel { return NivelSeguro }

func (s *SalvarNaMemoria) Executar(_ context.Context, args map[string]any) (string, error) {
	acao, _ := args["acao"].(string)
	if acao == "" {
		acao = "acrescentar"
	}
	assunto, _ := args["assunto"].(string)
	texto, _ := args["texto"].(string)
	antigo, _ := args["antigo"].(string)
	if strings.TrimSpace(assunto) == "" {
		return "", fmt.Errorf("parâmetro assunto é obrigatório")
	}

	switch acao {
	case "acrescentar", "substituir":
		if strings.TrimSpace(texto) == "" {
			return "", fmt.Errorf("parâmetro texto é obrigatório para %s", acao)
		}
		if err := s.recusarSegredo(texto); err != nil {
			return "", err
		}
	case "remover":
	default:
		return "", fmt.Errorf("acao %q desconhecida: use acrescentar, substituir ou remover", acao)
	}
	// antigo vazio em substituir/remover: o Vault recusa, sem escrever.

	slug := s.Vault.Slug(assunto)
	switch acao {
	case "substituir":
		n, err := s.Vault.Substituir(assunto, antigo, texto)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Troquei, no assunto %q: «%s» → «%s»%s.", slug, antigo, texto, emQuantas(n)), nil
	case "remover":
		n, err := s.Vault.Remover(assunto, antigo)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Removi do assunto %q: «%s»%s.", slug, antigo, emQuantas(n)), nil
	}

	if err := s.Vault.Acrescentar(assunto, texto); err != nil {
		if jaExiste(err) {
			return fmt.Sprintf("Já estava na memória, no assunto %q.", slug), nil
		}
		return "", err
	}
	return fmt.Sprintf("Guardado na memória, no assunto %q.", slug), nil
}

func emQuantas(n int) string {
	if n > 1 {
		return fmt.Sprintf(" (%d linhas)", n)
	}
	return ""
}

// recusarSegredo vale para o texto de acrescentar E de substituir (D8). As
// mensagens nunca repetem o valor: o erro volta ao modelo, vai ao banco e à
// tela.
func (s *SalvarNaMemoria) recusarSegredo(texto string) error {
	if s.Segredos != nil && s.Segredos.Contem(texto) {
		return fmt.Errorf("essa nota contém um valor secreto que você leu de um arquivo; " +
			"guarde só a conclusão, sem o valor")
	}
	if higiene.ParecaCredencial(texto) {
		return fmt.Errorf("essa nota parece conter uma credencial; guarde só a conclusão, sem o valor")
	}
	return nil
}
