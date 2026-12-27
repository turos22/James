//go:build windows

package ferramentas

import (
	"context"
	"errors"
)

// No Windows não há índice: a busca por nome sempre varre.
func rodarIndiceDoSistema(context.Context, []string, func(string) bool) error {
	return errors.New("sem índice de arquivos nesta plataforma")
}
