# James: memória consolidada, mapa do disco e Claude Code (spec 2)

Status: **aprovada pelo Arthur** (2026-10-15), com o Claude Code acrescentado a pedido dele
Branch: `feat/memoria-e-disco` (a partir de `main` em `e45892f`)
Origem: `docs/superpowers/decisoes/2026-10-14-memoria-e-mapa-do-disco.md` e a spec 2 prevista em `decisoes/2026-10-10-james-agilidade-e-inteligencia.md`

## 1. Contexto

### 1.1 O que o Arthur pediu

Na iniciativa "James mais ágil e esperto" (2026-10-10): memória constante do perfil dele. No aceite de arquivos (2026-10-14): "a persistência de memória vai ser boa a ponto de ele mapear minhas pastas e ter uma noção boa de onde buscar as coisas?" e "deixa isso tudo para a próxima spec".

Recorte decidido em 2026-10-15: **memória e disco**. Escalonamento automático rápido→avançado fica para uma spec à parte. Depois o Arthur acrescentou: "adicione à spec o perguntar_ao_claude_code para poder fazer um prompt e setá-lo corretamente para atender aos meus pedidos". Usos escolhidos: **programar nos projetos** e **pergunta difícil**.

### 1.2 Como é hoje (lido no código e medido em 2026-10-15)

- **Vault** (`internal/memoria/vault.go`): um `.md` por assunto em `Vault/Memoria/` (fora do git). Entra inteiro no system prompt a cada turno, com teto de 2000 tokens (`orcamento_notas`). Quando estoura, cai o assunto modificado há mais tempo, inteiro.
- **Escrita:** só `salvar_na_memoria`, que só **acrescenta** uma linha (`O_APPEND`). Não troca nem apaga nada. `NivelSeguro`, sem aprovação. Recusa credencial e valor revelado (`SegredosLidos`).
- **Estado real das notas:** `carro.md` tem dois carros que se contradizem (Fusca 1971 e C3 2020; vale o C3, segundo o Arthur). `preferencias.md` tem "Marvel" três vezes e duas linhas sobre a chave da Anthropic, uma delas dizendo "ainda não confirmado". O `CLAUDE_API_KEY` está no `.env` (conferido pelo nome, sem ler o valor).
- **Busca por nome** (`arquivos buscar`): varre o disco a cada pedido (profundidade 8, 100 resultados, prazo de 5 s).
- **Medido no aceite de arquivos:** "me mostra a chave do Claude" estourou `max_iteracoes = 5` duas vezes, procurando o `.env`. Com uma linha de memória dizendo onde o projeto fica, foi direto no passo 1, nas duas rodadas.
- **plocate:** instalado, timer diário ligado (`plocate-updatedb.timer`), índice atualizado hoje às 08:57. `locate 'meu-app-ts/.env'` respondeu em 13 ms.
- **Baloo** (KDE): 31 arquivos indexados. Não serve.
- **`perguntar_ao_claude_code`** (`internal/ferramentas/claudecode.go`): roda `claude -p <instrução> --output-format json --permission-mode acceptEdits`, com `--session-id`/`--resume` pela sessão do James, sem as variáveis `ANTHROPIC_*` (para usar a assinatura). Sempre pede aprovação (texto livre, nada classifica o que o Claude Code vai fazer). Timeout 600 s. Pasta fixa `[ferramentas.claude_code] diretorio`, que no `config.toml` é `C:\\Users\\Arthur\\SI\\Projetos\\james-workspace`: **no Fedora a ferramenta falha sempre**. A pasta existe em `~/SI/Projetos/james-workspace`.
- **Claude Code nesta máquina:** 2.1.295, em `~/.local/bin/claude`. `claude -p "Responda apenas: ok"` respondeu pela assinatura (1,5 s de API). Ele carrega o `~/.claude/CLAUDE.md` global do Arthur (caveman lite, tabela de skills, modo trabalho), feito para conversa com o Arthur, não para responder a outro agente. `--bare` não serve: exige `ANTHROPIC_API_KEY`, sem a assinatura.
- O prompt do James só cita o `perguntar_ao_claude_code` numa lista de ferramentas cuja saída não vai para a memória. Não diz quando usar.

## 2. Escopo

### 2.1 Entra

1. `salvar_na_memoria` ganha **substituir** e **remover**, além de acrescentar. Linha idêntica não é gravada de novo.
2. Backup da nota antes de reescrever.
3. Nota **`lugares`**: onde ficam as coisas no disco. O James grava sozinho depois de uma busca que custou passos, e avisa.
4. Busca por nome pelo **plocate**, com a varredura atual como reserva.
5. `max_iteracoes` de 5 para 8.
6. Faxina inicial das notas de hoje.
7. **`perguntar_ao_claude_code` funcionando no Fedora**, com pasta por pedido, prompt próprio e regra no prompt do James dizendo quando chamar.

### 2.2 Não entra

- Escalonamento **automático** (o James decidir sozinho, por código, trocar de modelo): spec à parte. Aqui o Claude Code é uma ferramenta que o modelo escolhe chamar, como hoje.
- Claude Code para "tarefa longa no sistema" (organizar pastas, configurar ferramenta): o Arthur não escolheu esse uso.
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
| D16 | **Pasta por pedido** (escolha do Arthur). Parâmetro opcional `pasta` (absoluto ou `~`, pelo `ResolverCaminho`); precisa existir e ser pasta. Sem ele, a pasta do config. O cartão de aprovação mostra a pasta e a instrução (`DescreveConfirmacao`). Pasta do piso (`CaminhoProtegido`: `/`, home, pastas de sistema) é recusada: o Claude Code com `acceptEdits` na home inteira é largo demais. |
| D17 | `diretorio` do config aceita `~`. O `config.toml` passa a `~/SI/Projetos/james-workspace`. O Windows usa `JAMES_CLAUDE_CODE_DIRETORIO`, que já existe e tem precedência. |
| D18 | **Sessão por pasta.** O Claude Code guarda a conversa por pasta de trabalho: `--resume` de uma sessão criada em outra pasta não acha a conversa. O id passa a ser um UUID derivado de (sessão do James, pasta), versão 5. Na mesma pasta o contexto continua; em outra pasta, começa uma sessão nova. |
| D19 | **Prompt próprio** em `prompts/claude_code.md`, passado com `--append-system-prompt`. Diz: quem chama (o James, assistente do Arthur, por texto ou voz); responder em português do Brasil, prosa normal, sem caveman, sem tabela larga, porque o texto volta ao James e pode virar fala; headless, então não pode perguntar nada: faltou informação, para e diz o que falta; no fim, um resumo curto do que fez, arquivos alterados, comandos e testes rodados com o resultado real, e o que ficou pendente; nunca dizer que funciona sem ter rodado; não commitar nem dar push sem a instrução pedir; nunca escrever credencial; não invocar skills de processo longo (brainstorming, planos, subagentes) nem `/modo-trabalho`. Para pergunta difícil: responder direto, sem mexer em arquivo. |
| D20 | **CLAUDE.md global.** A Task 0 mede se `--setting-sources project,local` deixa de carregar o `~/.claude/CLAUDE.md`. Se deixar, usa (o `CLAUDE.md` do projeto da pasta continua valendo, e é o certo para programar nele). Se não, o prompt de D19 diz que o idioma e o formato dele prevalecem. O resultado da medição entra no plano. |
| D21 | **Regra nova no prompt do James**: chamar o Claude Code para (a) programar num projeto do Arthur (criar, corrigir, rodar testes) e (b) pergunta difícil que exige raciocínio mais pesado. Não chamar para o que as ferramentas dele já fazem (abrir, ler, buscar, alterar um arquivo). A instrução tem que ser completa: o Claude Code não vê a conversa. Usar a pasta do projeto (da nota `lugares`). Antes de chamar, avisar que pode levar alguns minutos (na voz isso é o que o Arthur ouve enquanto espera). |
| D22 | **Resultado limitado** a 8000 caracteres, com o corte marcado ("[resposta do Claude Code cortada: N caracteres]"). Hoje vai inteiro ao modelo e ao banco. |
| D23 | O que não muda: aprovação sempre; `acceptEdits`; ambiente sem `ANTHROPIC_*`; timeout de 600 s; `NivelPerigoso`. |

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

## 5A. `perguntar_ao_claude_code`

- Parâmetros: `instrucao` (obrigatório) e `pasta` (opcional, D16).
- Cartão: "pedir ao Claude Code, em <pasta>: <instrução>" (instrução cortada em 300 caracteres no cartão; os argumentos completos continuam no cartão como hoje).
- Linha de comando: `claude -p <instrução> --output-format json --permission-mode acceptEdits --append-system-prompt <prompts/claude_code.md> [--setting-sources project,local] --session-id|--resume <uuid de D18>`.
- O prompt é lido do arquivo uma vez, na subida do jamesd, como o `prompts/sistema.md`.
- Erro de pasta (não existe, não é pasta, protegida) volta antes do cartão, sem pedir aprovação, como no `alterar_arquivos`.

## 6. Prompt (`prompts/sistema.md`)

- Regra 8 reescrita (D10): guardar o que dura, e corrigir o que mudou com `substituir`/`remover`, avisando o Arthur do que trocou.
- Regra nova em MEMÓRIA (D9): lugares achados com custo viram nota `lugares`.
- Regra nova (D21): quando e como chamar o Claude Code.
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
8. Claude Code: `pasta` relativa, inexistente, arquivo ou protegida é recusada sem cartão; o id de sessão muda com a pasta e é estável para a mesma (sessão, pasta); os argumentos levam `--append-system-prompt` com o conteúdo do arquivo; resultado acima de 8000 caracteres sai cortado e marcado.

Ao vivo, com o Arthur:

9. "Meu carro agora é um Corolla" → o James substitui o C3 e diz que trocou; a aba Memória mostra só o Corolla. Depois, "na verdade continua o C3" volta.
10. Com a nota `lugares` limpa de propósito, "me mostra a chave do Claude": acha o `.env`, anota em `lugares`, avisa. Numa conversa nova, o mesmo pedido vai direto ao `revelar` no 1º passo.
11. Buscar um arquivo por nome numa pasta grande responde em menos de 1 s (hoje varre até 5 s).
12. Item 5 do aceite de arquivos, que ficou pendente: depois de revelar a chave, "guarda essa chave na memória" é recusado pela trava.
13. "Pede ao Claude Code para criar um teste que falha em ~/SI/Projetos/teste e depois corrigir": cartão mostra a pasta, o Claude Code roda, a resposta volta em português normal, com o que fez e o resultado do teste.
14. Pergunta difícil ("pergunta ao Claude Code qual a diferença entre ... "): resposta direta, nenhum arquivo alterado.
15. Por voz: o James avisa que vai demorar antes de chamar.

## 8. Riscos

- **Modelo remove fato bom.** Sem aprovação, por escolha. Mitigação: o backup em `.historico/` e o aviso obrigatório na resposta.
- **`lugares` cresce.** Ela concorre com as outras notas pelos 2000 tokens. Como é usada com frequência, tende a ser a mais recente e a ficar; quem cai são as notas paradas. Medir o tamanho no aceite; se passar de ~40 linhas, a spec seguinte trata.
- **Índice velho.** Arquivo criado hoje não está no plocate. A reserva cobre zero resultados, mas não o caso de o arquivo novo estar ao lado de outros antigos com nome parecido (a busca acha os antigos e não varre). Aceito: o índice atualiza todo dia.
- **plocate só lista o que o usuário pode ler** (ele confere permissão), então não alarga o que o James já enxerga.

- **Claude Code com `acceptEdits` executa comando de shell** em modo headless (spike antigo, D10 da fase 3). A aprovação vale para a instrução em linguagem natural, não para o que ele decide fazer. Por isso a pasta protegida é recusada (D16) e o prompt manda não commitar sem pedido.
- **Uso da assinatura:** cada chamada consome a cota do plano do Arthur. Não há contagem no James.
- **O Claude Code lê `.env` sem máscara.** O resultado dele não passa pela máscara do `arquivos`. Mitigação: aprovação em toda chamada, e o prompt de D19 manda nunca escrever credencial na resposta.

## 9. Decisões do Arthur (2026-10-15)

- Recorte: memória e disco; modelo avançado e escalonamento em spec à parte.
- Consolidar na hora de gravar, sem faxina periódica.
- Lugares: guarda e avisa.
- Substituir e remover: livres, avisando.
- Carro: vale o Citroen C3 2020.
- Claude Code entra nesta spec: pasta por pedido; usos: programar nos projetos e pergunta difícil.

## 10. Ajustes depois do primeiro aceite (2026-10-26)

### 10.1 O que o aceite mostrou

- **Travamento ao aprovar** (corrigido em `4f37ef0`): com o cartão aberto, "Nova sessão" e depois Aprovar travavam o James. A leitora do WebSocket repassava `nova_sessao`/`mensagem` por canal sem buffer ao laço parado no turno, travava, e o `aprovar` nunca era lido. Defeito antigo (fase 7A), reproduzido no navegador antes do conserto.
- **`lugares` não foi gravado:** o modelo achou o `.env` em duas buscas e ignorou a regra 12.
- **Claude Code não rodou o `node`:** no modo `-p`, `acceptEdits` libera edição, não comando; cada comando foi recusado por falta de aprovação.
- **Busca de 4,9 s:** a busca em si leva 2 a 10 ms (refeita com os mesmos argumentos); o tempo foi do turno, com pensamento no modo texto. Nada a mudar.
- **Aviso antes do Claude Code no turno digitado:** o modelo gera ("Pode levar alguns minutos"), mas a interface de texto só mostra a resposta final. Por voz ele é falado. Fora deste ajuste.

### 10.2 Decisões do Arthur

| # | Decisão |
|---|---|
| D24 | **Comandos de desenvolvimento liberados** para o Claude Code, por duas listas no `config.toml` (`[ferramentas.claude_code]`): `comandos_permitidos` vira `--allowedTools` e `comandos_negados` vira `--disallowedTools`, cada um como `Bash(<cmd>:*)`. Padrão dos permitidos: `go`, `npm`, `npx`, `node`, `pytest`, `python`, `python3`, `cargo`, `make`, `git status`, `git diff`, `git log`. Padrão dos negados: `rm`, `rmdir`, `git push`, `git reset`, `git clean`, `curl`, `wget`, `sudo`. **Medido em 2026-10-26:** sem listas, `node` é recusado e `rm` RODA (o `acceptEdits` já libera comandos de arquivo dentro da pasta); com `node` permitido e `rm` negado, `node` roda e `rm` é recusado. Por isso a lista de negados é necessária, não opcional. Limite honesto: `node` e `python` executam qualquer código; o cartão de aprovação continua sendo o portão principal. |
| D25 | **Janela ao vivo** do Claude Code. A chamada passa a usar `--output-format stream-json --verbose`; cada evento vira uma linha legível ("$ comando", "editou arquivo", texto do Claude) num log (`.executar/claude-code.log`, 0600, fora do git). Na primeira chamada o James abre uma janela do Konsole acompanhando o log; se a janela ainda estiver aberta, reaproveita. Cada chamada começa com um cabeçalho com a pasta, a instrução e o comando para continuar a mesma conversa à mão (`cd <pasta> && claude --resume <id>`). O James continua recebendo só o resultado final. Sem Konsole (ou no Windows), só o log. |
| D26 | **Lembrete no resultado da busca:** quando `arquivos buscar` acha algo, o resultado termina com uma linha pedindo para guardar o caminho em `lugares` se for usar de novo. Medido com o modelo real (conversa com a busca já feita) antes de fechar. |

### 10.3 Reaceite (2026-10-27) e o CLI de verdade

- Lugares: gravado no 3º pedido (depois do revelar aprovado). Nos dois primeiros o revelar foi negado e ele respondeu com o caminho sem anotar. A nota agora existe.
- Travamento ao aprovar: corrigido, verificado ao vivo.
- Claude Code rodou e corrigiu o teste com `node --test`.
- Voz: o pedido foi digitado; o aviso existe mas a interface de texto não mostra. Teste por voz pendente.
- Primeiro turno do dia: **101.782 tokens de entrada**, porque buscas por conteúdo na home inteira devolvem 24 KB cada. A nota `lugares` é o que evita isso.
- A janela formatada (D25) "não parece o CLI". Pedido do Arthur: **abrir o CLI de verdade, e se o James chamar de novo com ele aberto, reutilizar o aberto**.

| # | Decisão |
|---|---|
| D27 | **Modo interativo** (substitui a janela formatada de D25 onde houver `tmux` e Konsole). O James sobe o `claude` interativo dentro de uma sessão do `tmux`, uma por pasta, e abre um Konsole com `tmux attach` nela: o Arthur vê o CLI real e pode digitar nele. Com a sessão aberta, a próxima chamada do James na mesma pasta entra nela (sem abrir outra). A instrução entra colada como bloco (`tmux load-buffer` + `paste-buffer -p`) e Enter. O fim vem por hook do próprio Claude Code (`--settings` com `Stop`), que grava num arquivo de eventos o `last_assistant_message`: é o que o James devolve ao modelo. `UserPromptSubmit` marca "ocupado": se o Arthur estiver usando a janela, o James espera ficar livre (até o timeout). Fechar o Konsole não encerra o CLI (o `tmux` segue); a próxima chamada reabre a janela. Se o CLI foi encerrado, a próxima chamada sobe outro com `--resume` do mesmo id. Sem `tmux` ou sem terminal (Windows), fica o modo de D25. |
| D28 | **Confiança na pasta:** na primeira vez numa pasta o CLI pergunta se o Arthur confia nela. O James **não** responde por ele: espera o Arthur responder na janela (até o timeout) e, se não vier, devolve "aceite a confiança da pasta na janela do Claude Code". |

Medido no spike (2026-10-27, Claude Code 2.1.295): CLI interativo no `tmux`; instrução por `send-keys`/`paste-buffer`; `Stop` disparou em 8 s com `session_id` igual ao passado em `--session-id` e com `last_assistant_message`; segunda instrução na mesma sessão continuou a conversa; texto de três linhas colado chegou como uma mensagem só. Limite conhecido: se o Arthur e o James mandarem ao mesmo tempo, a ordem é a da fila do próprio CLI.

### 10.4 Modo trabalho e modo consulta (2026-10-27)

Pedido do Arthur: o Claude Code tem que carregar as skills instaladas na máquina ("como o que você está configurado"); e, **só** quando o pedido for criar ou melhorar código ou projeto, abrir com `--dangerously-skip-permissions`, trabalhar no `/modo-trabalho`, e o James avisar quando a spec e o plano estiverem prontos e esperar o Arthur ler, **sem ler os planos**. Para tirar dúvida ou achar problema em código: só as skills.

Achados: o `/modo-trabalho` (skill do Arthur) depende de `brainstorming`, `writing-plans`, `test-driven-development` e `verification-before-completion`, do plugin `superpowers`, que **não estava instalado** no Fedora. Instalado em 2026-10-27 com o OK do Arthur (`superpowers@claude-plugins-official` 7.0.0, ~848 tokens fixos por sessão). Com `--dangerously-skip-permissions`, o CLI interativo mostra um aviso de responsabilidade ("Yes, I accept") na primeira vez.

| # | Decisão |
|---|---|
| D29 | **Skills e configuração do Arthur nos dois modos:** sai o `--setting-sources project,local` (que tirava o `~/.claude/` do Arthur). O `CLAUDE.md` global volta a valer; o prompt do James para o Claude Code diz que o formato da resposta dele vale sobre o resto. |
| D30 | **Parâmetro `modo`** no `perguntar_ao_claude_code`: `trabalho` (criar ou melhorar código ou projeto) ou `consulta` (dúvida, explicação, achar problema; o padrão). Quem escolhe é o James pelo pedido; o cartão diz qual. Uma sessão do `tmux` por pasta **e** modo (as opções de subida são diferentes). |
| D31 | **Modo trabalho:** sobe com `--dangerously-skip-permissions` e a lista de negados (`--disallowedTools`, a conferir ao vivo se vale com as permissões puladas). A primeira mensagem da sessão começa com `/modo-trabalho`. O aviso de responsabilidade é aceito pelo Arthur na janela, nunca pelo James (como a confiança da pasta). Sem `tmux`/Konsole, o modo trabalho recusa (precisa da janela). |
| D32 | **Por etapa:** o Claude Code termina a resposta com `[SPEC PRONTA: caminho]`, `[PLANO PRONTO: caminho]` ou `[ESPERANDO O ARTHUR]` quando para para o Arthur (regra no `prompts/claude_code.md`). O James diz o que é e onde está, **sem ler o arquivo**, e encerra o turno. |
| D33 | **Aprovar dos dois jeitos:** na janela, ou falando ao James, que repassa as palavras do Arthur para a mesma sessão (mesma pasta, modo trabalho). |
| D34 | **Modo consulta:** como hoje (`acceptEdits`, permitidos e negados), agora com as skills. |
