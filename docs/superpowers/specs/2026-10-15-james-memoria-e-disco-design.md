# James: memória consolidada e mapa do disco (spec 2)

Status: **rascunho para aprovação do Arthur** (2026-10-15)
Branch: `feat/memoria-e-disco` (a partir de `main` em `e45892f`)
Origem: `docs/superpowers/decisoes/2026-10-14-memoria-e-mapa-do-disco.md` e a spec 2 prevista em `decisoes/2026-10-10-james-agilidade-e-inteligencia.md`

## 1. Contexto

### 1.1 O que o Arthur pediu

Na iniciativa "James mais ágil e esperto" (2026-10-10): memória constante do perfil dele. No aceite de arquivos (2026-10-14): "a persistência de memória vai ser boa a ponto de ele mapear minhas pastas e ter uma noção boa de onde buscar as coisas?" e "deixa isso tudo para a próxima spec".

Recorte decidido em 2026-10-15: **memória e disco**. Modelo avançado pela assinatura e escalonamento rápido→avançado ficam para uma spec à parte.

### 1.2 Como é hoje (lido no código e medido em 2026-10-15)

- **Vault** (`internal/memoria/vault.go`): um `.md` por assunto em `Vault/Memoria/` (fora do git). Entra inteiro no system prompt a cada turno, com teto de 2000 tokens (`orcamento_notas`). Quando estoura, cai o assunto modificado há mais tempo, inteiro.
- **Escrita:** só `salvar_na_memoria`, que só **acrescenta** uma linha (`O_APPEND`). Não troca nem apaga nada. `NivelSeguro`, sem aprovação. Recusa credencial e valor revelado (`SegredosLidos`).
- **Estado real das notas:** `carro.md` tem dois carros que se contradizem (Fusca 1971 e C3 2020; vale o C3, segundo o Arthur). `preferencias.md` tem "Marvel" três vezes e duas linhas sobre a chave da Anthropic, uma delas dizendo "ainda não confirmado". O `CLAUDE_API_KEY` está no `.env` (conferido pelo nome, sem ler o valor).
- **Busca por nome** (`arquivos buscar`): varre o disco a cada pedido (profundidade 8, 100 resultados, prazo de 5 s).
- **Medido no aceite de arquivos:** "me mostra a chave do Claude" estourou `max_iteracoes = 5` duas vezes, procurando o `.env`. Com uma linha de memória dizendo onde o projeto fica, foi direto no passo 1, nas duas rodadas.
- **plocate:** instalado, timer diário ligado (`plocate-updatedb.timer`), índice atualizado hoje às 08:57. `locate 'meu-app-ts/.env'` respondeu em 13 ms.
- **Baloo** (KDE): 31 arquivos indexados. Não serve.

## 2. Escopo

### 2.1 Entra

1. `salvar_na_memoria` ganha **substituir** e **remover**, além de acrescentar. Linha idêntica não é gravada de novo.
2. Backup da nota antes de reescrever.
3. Nota **`lugares`**: onde ficam as coisas no disco. O James grava sozinho depois de uma busca que custou passos, e avisa.
4. Busca por nome pelo **plocate**, com a varredura atual como reserva.
5. `max_iteracoes` de 5 para 8.
6. Faxina inicial das notas de hoje.

### 2.2 Não entra

- Modelo avançado pela assinatura (`claude -p`) e escalonamento: spec à parte. Fica registrado que o `[ferramentas.claude_code] diretorio` do `config.toml` aponta para um caminho do Windows, então o `perguntar_ao_claude_code` não funciona no Fedora hoje.
- Faxina periódica por modelo (job que reescreve o Vault). O Arthur escolheu consolidar na hora de gravar.
- Busca por **conteúdo** por índice. Continua varrendo.
- Mapa completo do disco na memória (não cabe nos 2000 tokens e envelhece).
- Windows: as ferramentas de arquivo não existem lá; o plocate também não. O código não pode quebrar `GOOS=windows go vet/build`.

## 3. Decisões

| # | Decisão |
|---|---|
| D1 | **Consolidar na hora de gravar** (escolha do Arthur). As notas já estão no prompt; o modelo vê o fato antigo e troca. Sem chamada extra de modelo. |
| D2 | `salvar_na_memoria` recebe `acao`: `acrescentar` (padrão, o comportamento de hoje), `substituir` (`assunto`, `antigo`, `texto`) e `remover` (`assunto`, `antigo`). `antigo` é a linha existente. |
| D3 | Casamento de `antigo`: igual à linha depois de normalizar espaços, maiúsculas e o `- ` inicial. Se não achar, o erro lista as linhas do assunto, para o modelo tentar de novo no mesmo turno. Se casar com mais de uma linha, troca todas e diz quantas. |
| D4 | **Sem aprovação, mas avisando** (escolha do Arthur). Substituir e remover continuam `NivelSeguro`. O resultado da ferramenta diz o que saiu e o que entrou, e o prompt manda o James contar ao Arthur ("troquei o Fusca pelo C3"). |
| D5 | Acrescentar uma linha que já existe (mesma normalização de D3) não grava e responde "já estava na memória". |
| D6 | Substituir e remover fazem ler-modificar-gravar **sob o mutex do Vault**, com escrita atômica (temporário + rename). Acrescentar continua com `O_APPEND`. O mutex cobre o jamesd, que é um processo só; dois processos gravando no mesmo Vault não estão cobertos (o comentário atual do `Acrescentar` cita a nuvem, que não existe hoje). |
| D7 | Antes de reescrever, a versão anterior vai para `Vault/Memoria/.historico/<assunto>-<data-hora>.md`. Ficam as 20 últimas versões de cada assunto. A pasta começa com ponto e o Vault já ignora subpasta, então não entra no prompt. Remover a última linha apaga o arquivo do assunto (com backup). |
| D8 | As travas de hoje valem para o `texto` de acrescentar **e** de substituir: credencial (`higiene.ParecaCredencial`) e valor revelado (`SegredosLidos`). |
| D9 | **Nota `lugares`** (escolha do Arthur: guarda e avisa). Regra nova no prompt: quando achar um arquivo ou pasta depois de mais de um passo de procura, guardar em `lugares` uma linha "o que é → caminho" e dizer "anotei onde fica". Só o caminho, nunca conteúdo nem valor. Se o lugar mudou, substituir a linha antiga (D2). |
| D10 | A regra de memória do prompt passa a mandar **corrigir em vez de acumular**: fato que muda (carro, emprego, fase de projeto) é `substituir`; fato errado é `remover`. A frase "o Arthur corrige o arquivo depois" sai, porque agora quem corrige é o James. |
| D11 | **Busca por nome pelo plocate.** `arquivos buscar` com `nome` e sem `conteudo` chama `plocate -0 -i -b -- <nome>` (lista de argumentos, sem shell, saída separada por NUL para nome com quebra de linha). **Sem `-l`:** o limite do plocate vale para o disco inteiro, antes do filtro de pasta, e cortaria resultado de uma pasta pequena com nome comum. A saída é lida em fluxo e o processo é encerrado ao chegar a 100 resultados aceitos. Fica com o que está dentro da pasta pedida e aplica as mesmas regras de hoje: ocultos, pastas de cache, profundidade 8, teto de 100. Cada resultado é conferido com `Lstat`, porque o índice pode citar arquivo já apagado. |
| D12 | **Reserva:** sem plocate no PATH, com erro, ou com **zero** resultados dentro da pasta, a busca varre o disco como hoje. Zero resultados pode ser arquivo criado depois da última atualização do índice (diária). |
| D13 | `nome` com `*`, `?` ou `[` vai ao plocate como glob; sem eles, como trecho. Os dois com `-b` (só o nome do arquivo), igual ao `casaNome` de hoje. |
| D14 | `max_iteracoes` de 5 para 8 no `config.toml`. Teto por tipo de pedido fica de fora: não há classificação de pedido hoje, e o caso medido cabe em 8. |
| D15 | **Faxina inicial**, feita uma vez pelo plano (não pelo James), com backup: `carro` fica só com o C3 2020; `preferencias` fica com uma linha de Marvel e Dragon Ball; as duas linhas da chave saem de `preferencias` e viram, em `lugares`, "O James (este projeto) fica em `~/SI/Projetos/Athena(Go)/meu-app-ts`; o `.env` dele tem a `CLAUDE_API_KEY`". |

## 4. `salvar_na_memoria`

- Parâmetros: `acao` (opcional, padrão `acrescentar`), `assunto`, `texto` (acrescentar e substituir), `antigo` (substituir e remover).
- Ação desconhecida é erro. `antigo` vazio em substituir/remover é erro.
- Respostas:
  - acrescentar: "Guardado na memória, no assunto X." ou "Já estava na memória, no assunto X."
  - substituir: "Troquei, no assunto X: «antigo» → «novo»."
  - remover: "Removi do assunto X: «antigo»."
- A descrição da ferramenta passa a dizer quando usar cada ação.
- O `vaultMemoria` (interface local, para não fechar o ciclo de import) ganha `Substituir` e `Remover`.

## 5. `arquivos buscar` com plocate

- Executor do plocate numa variável, como a lixeira, para os testes não dependerem do índice real.
- Prazo de 2 s para o plocate. Estourou, reserva (D12).
- A saída do plocate é um caminho por linha. Caminho fora da pasta pedida é descartado **antes** de qualquer outra regra.
- A resposta não muda de formato: o modelo não precisa saber de onde veio.
- Sem parâmetro novo nem aviso no resultado: a reserva de D12 cobre o caso de zero resultados, e o modelo não teria como pedir a varredura de outro jeito.
- Conferido em 2026-10-15: `plocate -i -b -- '.env.example'` respondeu em 4 ms; glob (`'*.toml'`) funciona com `-b`.

## 6. Prompt (`prompts/sistema.md`)

- Regra 8 reescrita (D10): guardar o que dura, e corrigir o que mudou com `substituir`/`remover`, avisando o Arthur do que trocou.
- Regra nova em MEMÓRIA (D9): lugares achados com custo viram nota `lugares`.
- O resto não muda.

## 7. Critérios de aceite

Automatizados (Go):

1. Substituir troca exatamente a linha casada; remover tira; o backup existe e tem o conteúdo anterior; só ficam 20 backups por assunto.
2. Linha repetida não é gravada de novo.
3. Substituir com `texto` contendo credencial ou valor revelado é recusado, e a nota não muda.
4. `antigo` que não existe devolve as linhas do assunto e não mexe no arquivo.
5. A busca pelo plocate descarta caminho fora da pasta, oculto, de cache e apagado; com zero resultados, cai na varredura; sem plocate, cai na varredura.
6. O plocate recebe `--` antes do nome (nome começando com hífen não vira opção).
7. Mutação controlada em cada regra nova, com contagem de trocas.

Ao vivo, com o Arthur:

8. "Meu carro agora é um Corolla" → o James substitui o C3 e diz que trocou; a aba Memória mostra só o Corolla.
9. Com a nota `lugares` limpa de propósito, "me mostra a chave do Claude": acha o `.env`, anota em `lugares`, avisa. Numa conversa nova, o mesmo pedido vai direto ao `revelar` no 1º passo.
10. Buscar um arquivo por nome numa pasta grande responde em menos de 1 s (hoje varre até 5 s).
11. Item 5 do aceite de arquivos, que ficou pendente: depois de revelar a chave, "guarda essa chave na memória" é recusado pela trava.

## 8. Riscos

- **Modelo remove fato bom.** Sem aprovação, por escolha. Mitigação: o backup em `.historico/` e o aviso obrigatório na resposta.
- **`lugares` cresce.** Ela concorre com as outras notas pelos 2000 tokens. Como é usada com frequência, tende a ser a mais recente e a ficar; quem cai são as notas paradas. Medir o tamanho no aceite; se passar de ~40 linhas, a spec seguinte trata.
- **Índice velho.** Arquivo criado hoje não está no plocate. A reserva cobre zero resultados, mas não o caso de o arquivo novo estar ao lado de outros antigos com nome parecido (a busca acha os antigos e não varre). Aceito: o índice atualiza todo dia.
- **plocate só lista o que o usuário pode ler** (ele confere permissão), então não alarga o que o James já enxerga.

## 9. Decisões do Arthur (2026-10-15)

- Recorte: memória e disco; modelo avançado e escalonamento em spec à parte.
- Consolidar na hora de gravar, sem faxina periódica.
- Lugares: guarda e avisa.
- Substituir e remover: livres, avisando.
- Carro: vale o Citroen C3 2020.
