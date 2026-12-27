//go:build unix

package ferramentas

import (
	"bufio"
	"context"
	"os/exec"
)

// rodarIndiceDoSistema roda o plocate e lê a saída em fluxo. Quando cada pede
// para parar, o processo é encerrado: não há por que ler o resto do disco.
func rodarIndiceDoSistema(ctx context.Context, args []string, cada func(string) bool) error {
	ctx, cancelar := context.WithTimeout(ctx, prazoDoIndice)
	defer cancelar()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	saida, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err // sem plocate no PATH
	}
	leitor := bufio.NewScanner(saida)
	leitor.Buffer(make([]byte, 64*1024), 1<<20)
	leitor.Split(dividirPorNUL)
	parou := false
	for leitor.Scan() {
		if !cada(leitor.Text()) {
			parou = true
			cancelar()
			break
		}
	}
	errLeitura := leitor.Err()
	errEspera := cmd.Wait()
	switch {
	case parou:
		return nil
	case ctx.Err() != nil:
		return ctx.Err() // prazo estourado
	case errLeitura != nil:
		return errLeitura
	}
	// Saída 1 do plocate é "nada achado": vira erro, e a busca cai na
	// varredura, que é o certo para arquivo criado depois do índice.
	return errEspera
}
