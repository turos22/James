package ferramentas

import (
	"bytes"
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

// Janela ao vivo do Claude Code (spec 2026-10-15, D25): o Arthur vê o que ele
// lê, edita e roda enquanto trabalha; o James continua recebendo só o
// resultado final.

// eventoDoStream é o recorte de uma linha do --output-format stream-json.
type eventoDoStream struct {
	Type    string `json:"type"`
	Subtype string `json:"subtype"`
	Message *struct {
		Content []struct {
			Type    string         `json:"type"`
			Text    string         `json:"text"`
			Name    string         `json:"name"`
			Input   map[string]any `json:"input"`
			IsError bool           `json:"is_error"`
			Content any            `json:"content"`
		} `json:"content"`
	} `json:"message"`
	Result     string `json:"result"`
	IsError    bool   `json:"is_error"`
	DurationMs int    `json:"duration_ms"`
}

// resultadoDoStream acha a linha "result" (não é a última: vêm resumos de
// sistema depois). Aceita também o JSON único do formato antigo.
func resultadoDoStream(bruto []byte) (resultadoClaudeCode, error) {
	for _, linha := range bytes.Split(bruto, []byte("\n")) {
		var e struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(linha, &e) != nil || e.Type != "result" {
			continue
		}
		var res resultadoClaudeCode
		if err := json.Unmarshal(linha, &res); err != nil {
			return resultadoClaudeCode{}, fmt.Errorf("saída do Claude Code em formato inesperado: %w", err)
		}
		return res, nil
	}
	var res resultadoClaudeCode
	if err := json.Unmarshal(bytes.TrimSpace(bruto), &res); err == nil && (res.Result != "" || res.IsError) {
		return res, nil
	}
	return resultadoClaudeCode{}, errors.New("saída do Claude Code em formato inesperado: sem a linha result")
}

const linhasDeSaidaNaJanela = 20

// linhasLegiveis traduz um evento do stream para o que a janela mostra. Evento
// de sistema e linha que não é JSON somem.
func linhasLegiveis(linha []byte) []string {
	var e eventoDoStream
	if json.Unmarshal(bytes.TrimSpace(linha), &e) != nil {
		return nil
	}
	if e.Type == "result" {
		if e.IsError {
			return []string{"— terminou com erro —", ""}
		}
		return []string{fmt.Sprintf("— terminou em %.0f s —", float64(e.DurationMs)/1000), ""}
	}
	if e.Message == nil { // eventos de sistema (init, resumos, limite de uso)
		return nil
	}
	var saida []string
	for _, c := range e.Message.Content {
		switch c.Type {
		case "text":
			if t := strings.TrimSpace(c.Text); t != "" {
				saida = append(saida, "Claude: "+strings.ReplaceAll(t, "\n", "\n        "))
			}
		case "tool_use":
			saida = append(saida, descreverFerramenta(c.Name, c.Input))
		case "tool_result":
			saida = append(saida, descreverResultado(c.Content, c.IsError)...)
		}
	}
	return saida
}

func descreverFerramenta(nome string, entrada map[string]any) string {
	texto := func(chave string) string { v, _ := entrada[chave].(string); return v }
	switch nome {
	case "Bash":
		return "$ " + texto("command")
	case "Write":
		return "+ criou " + texto("file_path")
	case "Edit", "MultiEdit", "NotebookEdit":
		return "✎ editou " + texto("file_path")
	case "Read":
		return "lendo " + texto("file_path")
	case "Grep", "Glob":
		return "procurando " + texto("pattern")
	}
	return nome
}

// descreverResultado mostra o começo da saída de um comando (é onde está o
// resultado do teste) e o erro inteiro, até um teto de linhas.
func descreverResultado(conteudo any, erro bool) []string {
	var texto string
	switch v := conteudo.(type) {
	case string:
		texto = v
	case []any:
		for _, parte := range v {
			if m, ok := parte.(map[string]any); ok {
				if t, ok := m["text"].(string); ok {
					texto += t
				}
			}
		}
	}
	texto = strings.TrimSpace(texto)
	if texto == "" || (!erro && (strings.HasPrefix(texto, "File created successfully") || strings.Contains(texto, "has been updated successfully"))) {
		return nil
	}
	linhas := strings.Split(texto, "\n")
	marca := "  │ "
	if erro {
		marca = "  ✗ "
	}
	var saida []string
	for i, l := range linhas {
		if i == linhasDeSaidaNaJanela {
			saida = append(saida, fmt.Sprintf("%s… (+%d linhas)", marca, len(linhas)-i))
			break
		}
		saida = append(saida, marca+l)
	}
	return saida
}

// JanelaAoVivo é o log legível e a janela de terminal que o acompanha.
type JanelaAoVivo struct {
	// Caminho do log (criado 0600: o Claude Code pode ler arquivo sensível).
	Caminho string
	// Terminal é o comando da janela, sem o caminho do log, que vai no fim
	// (ex.: konsole -p tabtitle=… -e tail -n +1 -F). Vazio: só o log.
	Terminal []string

	// abrir é injetável nos testes; devolve uma função que diz se a janela
	// ainda está aberta.
	abrir func(args []string) (func() bool, error)

	mu   sync.Mutex
	viva func() bool
}

// NovaJanelaAoVivo usa o processo de verdade: a janela está aberta enquanto o
// processo do terminal vive (medido com o Konsole: ele não forka).
func NovaJanelaAoVivo(caminho string, terminal []string) *JanelaAoVivo {
	return &JanelaAoVivo{Caminho: caminho, Terminal: terminal, abrir: abrirTerminal}
}

func abrirTerminal(args []string) (func() bool, error) {
	cmd := exec.Command(args[0], args[1:]...)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	var mu sync.Mutex
	aberta := true
	go func() {
		_ = cmd.Wait()
		mu.Lock()
		aberta = false
		mu.Unlock()
	}()
	return func() bool { mu.Lock(); defer mu.Unlock(); return aberta }, nil
}

// Comecar escreve o cabeçalho de uma chamada e abre a janela se não houver
// uma aberta.
func (j *JanelaAoVivo) Comecar(pasta, instrucao, sessao string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if r := []rune(instrucao); len(r) > 500 {
		instrucao = string(r[:500]) + "…"
	}
	cabecalho := []string{
		"──────── " + time.Now().Format("15:04:05") + " · Claude Code em " + pasta,
		"Pedido: " + instrucao,
	}
	if sessao != "" {
		cabecalho = append(cabecalho, "Para continuar esta conversa à mão: cd '"+pasta+"' && claude --resume "+sessao)
	}
	if err := j.acrescentar(append(cabecalho, "")); err != nil {
		return err
	}
	if len(j.Terminal) == 0 || j.abrir == nil || (j.viva != nil && j.viva()) {
		return nil
	}
	viva, err := j.abrir(append(append([]string(nil), j.Terminal...), j.Caminho))
	if err != nil {
		return fmt.Errorf("abrir a janela ao vivo: %w", err)
	}
	j.viva = viva
	return nil
}

// Escrever acrescenta linhas ao log. Falha de escrita só é ignorada: a janela
// é para acompanhar, o James não depende dela.
func (j *JanelaAoVivo) Escrever(linhas []string) {
	if len(linhas) == 0 {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	_ = j.acrescentar(linhas)
}

func (j *JanelaAoVivo) acrescentar(linhas []string) error {
	if err := os.MkdirAll(filepath.Dir(j.Caminho), 0o755); err != nil {
		return err
	}
	arq, err := os.OpenFile(j.Caminho, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer arq.Close()
	_, err = arq.WriteString(strings.Join(linhas, "\n") + "\n")
	return err
}
