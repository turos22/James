package memoria

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Corrigir a memória em vez de só acumular (spec 2026-10-15 memória e disco,
// D2 a D7): o modelo vê a nota no prompt e troca o fato que mudou.

// ErrJaExiste: Acrescentar de uma linha que a nota já tem (D5). O método
// JaExiste deixa o pacote ferramentas reconhecer o caso por errors.As sem
// importar memoria (fecharia o ciclo memoria → agente → ferramentas).
var ErrJaExiste error = erroJaExiste{}

type erroJaExiste struct{}

func (erroJaExiste) Error() string  { return "já estava na memória" }
func (erroJaExiste) JaExiste() bool { return true }

// pastaDoHistorico guarda a versão anterior de cada nota reescrita. Começa com
// ponto e é pasta: carregarNotas e Assuntos já pulam, então não entra no prompt.
const pastaDoHistorico = ".historico"

// versoesNoHistorico é quantas versões anteriores ficam por assunto (D7).
const versoesNoHistorico = 20

// normalizarLinha é a comparação de "mesma linha" (D3): sem o "- " da lista,
// espaço achatado e sem caixa. "o arthur GOSTA  de marvel." casa com
// "- O Arthur gosta de Marvel.".
func normalizarLinha(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "-")
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func (v *Vault) instante() time.Time {
	if v.agora != nil {
		return v.agora()
	}
	return time.Now()
}

// jaTemLinha diz se a nota em caminho tem uma linha igual a texto (D3).
// Chamar com v.mu travado.
func jaTemLinha(caminho, texto string) (bool, error) {
	bruto, err := os.ReadFile(caminho)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("erro ao ler nota: %w", err)
	}
	procurada := normalizarLinha(texto)
	for _, linha := range strings.Split(string(bruto), "\n") {
		if normalizarLinha(linha) == procurada {
			return true, nil
		}
	}
	return false, nil
}

// Substituir troca as linhas iguais a antigo (D3) por novo e devolve quantas
// trocou. Linhas que ficarem repetidas depois da troca viram uma só (D5).
func (v *Vault) Substituir(assunto, antigo, novo string) (int, error) {
	novo = strings.Join(strings.Fields(novo), " ")
	if novo == "" {
		return 0, fmt.Errorf("texto novo da nota vazio")
	}
	return v.reescrever(assunto, antigo, func(string) (string, bool) { return "- " + novo, true })
}

// Remover tira as linhas iguais a antigo e devolve quantas. Sem linha
// nenhuma, o arquivo do assunto é apagado (o backup fica).
func (v *Vault) Remover(assunto, antigo string) (int, error) {
	return v.reescrever(assunto, antigo, func(string) (string, bool) { return "", false })
}

// reescrever é o ler-modificar-gravar de Substituir e Remover (D6): sob v.mu
// (o mesmo do Acrescentar), backup antes, e escrita atômica.
func (v *Vault) reescrever(assunto, antigo string, trocar func(linha string) (string, bool)) (int, error) {
	procurada := normalizarLinha(antigo)
	if procurada == "" {
		return 0, fmt.Errorf("diga qual linha da nota mudar (antigo vazio)")
	}
	caminho, err := ResolverCaminho(v.Raiz, assunto)
	if err != nil {
		return 0, err
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	bruto, err := os.ReadFile(caminho)
	if os.IsNotExist(err) {
		return 0, fmt.Errorf("não existe nota no assunto %q", SlugAssunto(assunto))
	}
	if err != nil {
		return 0, fmt.Errorf("erro ao ler nota: %w", err)
	}

	var atuais, saida []string
	vistas := map[string]bool{}
	trocadas := 0
	for _, linha := range strings.Split(strings.ReplaceAll(string(bruto), "\r\n", "\n"), "\n") {
		if strings.TrimSpace(linha) == "" {
			continue
		}
		atuais = append(atuais, linha)
		if normalizarLinha(linha) == procurada {
			trocadas++
			nova, fica := trocar(linha)
			if !fica {
				continue
			}
			linha = nova
		}
		if chave := normalizarLinha(linha); !vistas[chave] {
			vistas[chave] = true
			saida = append(saida, linha)
		}
	}
	if trocadas == 0 {
		// O erro volta ao modelo com as linhas atuais: ele tenta de novo no
		// mesmo turno, com o texto certo.
		return 0, fmt.Errorf("não achei essa linha no assunto %q. Linhas atuais:\n%s",
			SlugAssunto(assunto), strings.Join(atuais, "\n"))
	}

	if err := v.guardarVersaoAnterior(SlugAssunto(assunto), bruto); err != nil {
		return 0, err
	}
	if len(saida) == 0 {
		if err := os.Remove(caminho); err != nil {
			return 0, fmt.Errorf("erro ao apagar nota vazia: %w", err)
		}
		return trocadas, nil
	}
	if err := gravarAtomico(caminho, strings.Join(saida, "\n")+"\n"); err != nil {
		return 0, err
	}
	return trocadas, nil
}

// guardarVersaoAnterior grava o conteúdo atual em .historico/<slug>.<instante>.md
// e deixa só as versoesNoHistorico mais novas do assunto. O ponto separa o
// slug ([a-z0-9-]) do instante, então "carro." nunca casa com "carro-novo.";
// e o instante com nanossegundos faz a ordem do nome ser a do tempo.
func (v *Vault) guardarVersaoAnterior(slug string, conteudo []byte) error {
	pasta := filepath.Join(v.Raiz, pastaDoHistorico)
	if err := os.MkdirAll(pasta, 0o755); err != nil {
		return fmt.Errorf("erro ao criar histórico da memória: %w", err)
	}
	instante := v.instante().UTC()
	nome := filepath.Join(pasta, slug+"."+instante.Format("20060102-150405.000000000")+".md")
	for {
		if _, err := os.Lstat(nome); os.IsNotExist(err) {
			break
		}
		instante = instante.Add(time.Nanosecond)
		nome = filepath.Join(pasta, slug+"."+instante.Format("20060102-150405.000000000")+".md")
	}
	if err := os.WriteFile(nome, conteudo, 0o644); err != nil {
		return fmt.Errorf("erro ao guardar versão anterior da nota: %w", err)
	}

	entradas, err := os.ReadDir(pasta)
	if err != nil {
		return fmt.Errorf("erro ao ler histórico da memória: %w", err)
	}
	var doAssunto []string
	for _, e := range entradas {
		if !e.IsDir() && strings.HasPrefix(e.Name(), slug+".") {
			doAssunto = append(doAssunto, e.Name())
		}
	}
	sort.Strings(doAssunto)
	for len(doAssunto) > versoesNoHistorico {
		if err := os.Remove(filepath.Join(pasta, doAssunto[0])); err != nil {
			return fmt.Errorf("erro ao podar histórico da memória: %w", err)
		}
		doAssunto = doAssunto[1:]
	}
	return nil
}

// gravarAtomico escreve num temporário da mesma pasta e troca de nome: queda
// no meio não deixa nota pela metade. O temporário não termina em .md, então
// nunca é lido como nota.
func gravarAtomico(caminho, conteudo string) error {
	temporario, err := os.CreateTemp(filepath.Dir(caminho), ".nota-*")
	if err != nil {
		return fmt.Errorf("erro ao gravar nota: %w", err)
	}
	nome := temporario.Name()
	if _, err := temporario.WriteString(conteudo); err != nil {
		temporario.Close()
		os.Remove(nome)
		return fmt.Errorf("erro ao gravar nota: %w", err)
	}
	if err := temporario.Chmod(0o644); err != nil {
		temporario.Close()
		os.Remove(nome)
		return fmt.Errorf("erro ao gravar nota: %w", err)
	}
	if err := temporario.Close(); err != nil {
		os.Remove(nome)
		return fmt.Errorf("erro ao gravar nota: %w", err)
	}
	if err := os.Rename(nome, caminho); err != nil {
		os.Remove(nome)
		return fmt.Errorf("erro ao gravar nota: %w", err)
	}
	return nil
}
