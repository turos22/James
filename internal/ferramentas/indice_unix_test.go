//go:build unix

package ferramentas

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Com o plocate de verdade: acha o go.mod deste repositório, que existe desde
// muito antes da última atualização do índice, e para quando pedido.
func TestIndiceDoSistemaDeVerdade(t *testing.T) {
	if _, err := exec.LookPath("plocate"); err != nil {
		t.Skip("sem plocate nesta máquina")
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	linhas, _, err := buscarPeloIndice(context.Background(), repo, opcoesBusca{Nome: "go.mod"})
	if err != nil {
		t.Fatalf("buscarPeloIndice: %v", err)
	}
	quer := "arquivo  " + filepath.Join(repo, "go.mod")
	achou := false
	for _, l := range linhas {
		achou = achou || l == quer
	}
	if !achou {
		t.Errorf("não achou %q em %v", quer, linhas)
	}

	inicio := time.Now()
	vistos := 0
	err = rodarIndiceDoSistema(context.Background(), comandoDoIndice("*.go"), func(string) bool {
		vistos++
		return vistos < 3
	})
	if err != nil || vistos != 3 {
		t.Errorf("parar no 3º: vistos=%d err=%v", vistos, err)
	}
	if d := time.Since(inicio); d > prazoDoIndice {
		t.Errorf("parar levou %s: o processo não foi encerrado", d)
	}
}
