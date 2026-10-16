package ferramentas

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Busca por nome pelo índice do sistema (spec 2026-10-15 memória e disco, D11
// a D13). O plocate responde em milissegundos o que a varredura leva até 5 s;
// o índice é atualizado uma vez por dia, e por isso buscarArquivos cai na
// varredura quando o índice falha ou não acha nada (D12).

// executorDoIndice roda o índice e entrega cada caminho a cada, que devolve
// false para parar. É uma variável, como a lixeira, para os testes não
// dependerem do índice real.
type executorDoIndice func(ctx context.Context, args []string, cada func(caminho string) bool) error

var rodarIndice executorDoIndice = rodarIndiceDoSistema

const prazoDoIndice = 2 * time.Second

// comandoDoIndice é lista de argumentos, nunca shell, com "--" antes do nome:
// um nome começando com hífen não vira opção. Sem -l: o limite do plocate vale
// para o disco inteiro, antes do filtro de pasta, e cortaria o resultado de
// uma pasta pequena com nome comum. -0 separa por NUL (nome com quebra de
// linha); -b compara só o nome do arquivo, como o casaNome.
func comandoDoIndice(nome string) []string {
	return []string{"plocate", "-0", "-i", "-b", "--", nome}
}

// dividirPorNUL é o bufio.SplitFunc da saída do plocate -0.
func dividirPorNUL(dados []byte, noFim bool) (int, []byte, error) {
	if i := bytes.IndexByte(dados, 0); i >= 0 {
		return i + 1, dados[:i], nil
	}
	if noFim && len(dados) > 0 {
		return len(dados), dados, nil
	}
	return 0, nil, nil
}

// aceitarDoIndice aplica a um caminho vindo do índice as mesmas regras da
// varredura de buscarArquivos e devolve a linha no mesmo formato. Rel, e não
// prefixo de texto: /home/a/proj2 não está dentro de /home/a/proj.
func aceitarDoIndice(caminho, raiz string, o opcoesBusca, pularCache bool) (string, bool) {
	caminho = filepath.Clean(caminho)
	rel, err := filepath.Rel(raiz, caminho)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	partes := strings.Split(filepath.ToSlash(rel), "/")
	if len(partes) > profundidadeDaBusca {
		return "", false
	}
	if !o.IncluirOcultos {
		for _, p := range partes {
			if strings.HasPrefix(p, ".") {
				return "", false
			}
		}
	}
	if !casaNome(partes[len(partes)-1], o.Nome) {
		return "", false
	}
	// O índice pode citar arquivo apagado desde a última atualização.
	info, err := os.Lstat(caminho)
	if err != nil || info.Mode()&fs.ModeSymlink != 0 {
		return "", false // link: a varredura também não segue
	}
	if pularCache {
		for i, p := range partes {
			// A varredura pula a pasta de cache inteira, inclusive ela mesma.
			if pastasDeCache[p] && (i < len(partes)-1 || info.IsDir()) {
				return "", false
			}
		}
	}
	if info.IsDir() {
		return "pasta    " + caminho + "/", true
	}
	return "arquivo  " + caminho, true
}

// buscarPeloIndice devolve as linhas aceitas (até maxResultadosDaBusca) e se
// cortou. Erro (sem plocate, prazo, falha) volta para quem chama cair na
// varredura; resultado parcial de um índice que falhou é descartado.
func buscarPeloIndice(ctx context.Context, raiz string, o opcoesBusca) ([]string, bool, error) {
	pularCache := !raizDentroDeCache(raiz)
	var linhas []string
	cortou := false
	err := rodarIndice(ctx, comandoDoIndice(o.Nome), func(caminho string) bool {
		if linha, ok := aceitarDoIndice(caminho, raiz, o, pularCache); ok {
			linhas = append(linhas, linha)
		}
		if len(linhas) >= maxResultadosDaBusca {
			cortou = true
			return false
		}
		return true
	})
	if err != nil {
		return nil, false, err
	}
	return linhas, cortou, nil
}
