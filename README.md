# ATLAS — Assistente Pessoal Executivo e Socrático (Go)

ATLAS é um assistente de organização pessoal operado via Telegram (voz e texto), construído em **Go**. Seu núcleo é transformar atividades, hábitos e estudos em passos práticos, gratuitos e compatíveis com o tempo escolhido pelo usuário, integrados à agenda, ao checklist e ao briefing diário.

---

## 🛡️ Pilares de Segurança e Performance

- **Webhook restrito:** exige `TELEGRAM_CHAT_ID` e `TELEGRAM_SECRET_TOKEN`. Sem ambos, responde 503 e não processa a mensagem. Use o mesmo segredo ao registrar o webhook no Telegram.
- **Validação Segura de Webhook:** O cabeçalho `X-Telegram-Bot-Api-Secret-Token` é validado em tempo constante (`subtle.ConstantTimeCompare`).
- **Arquivos Temporários Seguros:** Áudios baixados são salvos em arquivos com permissão `0600` e removidos imediatamente após a transcrição.
- **Banco Blindado:** SQLite local em modo `WAL`, queries parametrizadas (anti SQL-injection) e permissões restritas.
- **Alta Velocidade:** Servidor HTTP nativo em Go, sem PHP-FPM, sem dependências externas de runtime, consumo de ~11MB de RAM.

---git

## ⚡ Comandos Rápidos no Telegram

- `/ajuda` ou `/help` — Exibe todos os comandos disponíveis.
- `/dia` — Visão geral do dia, usando os mesmos dados dos módulos abaixo.
- `/agenda` — Todos os compromissos, agrupados por atividade, dia e horário.
- `/lembretes` — Somente mensagens fixas programadas.
- “Me lembre só hoje às 19h de beber água” — agenda uma mensagem única no fuso do bot. `/lembrete criar amanhã 19:00 beber água` também funciona. O envio depende do scheduler ou cron ativo.
- “Marque uma consulta amanhã” — o ATLAS guarda um rascunho e pergunta horário, duração, deslocamento e preparo que faltarem. Responda `0` se não precisar de trajeto ou preparo, ou `cancelar` para descartar. A saída e o início do preparo já incluem a margem de 15%, arredondada para cima em cada etapa.
- “Faça um debate sobre estudar de manhã ou à noite” — encaminha o tema ao conselho de especialistas (`/swarm`).
- `/automacoes` — Somente consultas/ações programadas, como briefing e liturgia.
- `/lembrete <id> horario HH:MM` — Altera um lembrete.
- `/automacao <id> horario HH:MM` — Altera uma automação.
- `/hoje` — Exibe a agenda de hoje com os alertas de preparo e saída (+15% de margem).
- `/metas` — Lista os objetivos em andamento.
- `/ideias` — Lista ideias anotadas e seus questionamentos socráticos.
- `/backup` — Dispara backup manual imediato do banco SQLite para o Telegram.

---

## 🚀 Como Executar

### 1. Configurar o `.env`
Copie `.env.example` para `.env` e preencha as credenciais:
```bash
cp .env.example .env
nano .env
```

### 2. Compilar e Rodar
```bash
make build
make run
```
Ou diretamente:
```bash
go run ./cmd/atlas
```

### 3. Configurar Webhook no Telegram
```bash
curl -F "url=https://seu-dominio.com/webhook" \
     -F "secret_token=SEU_SECRET_TOKEN" \
     https://api.telegram.org/botSEU_TOKEN/setWebhook
```

## Briefing pessoal diário

O briefing reúne os itens escolhidos pelo usuário, na ordem configurada. Exemplos em linguagem natural:

- "Configure meu briefing às 07:00 com liturgia, santo do dia, um versículo sobre confiança, todos os compromissos, checklist e notícias sobre tecnologia."
- "Inclua no briefing este pensamento: focar no essencial."
- "Adicione um resumo dos meus emails de hoje ao briefing."
- "Mude o tema das notícias do briefing para economia."
- "Remova o santo do dia do briefing."

Comandos de consulta e manutenção:

- `/briefing` — gera o briefing agora.
- `/briefing config` — mostra composição e horário de envio.
- `/briefing configurar <descrição>` — define a composição completa.
- `/briefing adicionar <descrição>` — acrescenta itens preservando os anteriores.
- `/briefing remover <número>` — remove um item da composição.
- `/briefing horario 07:00` — define o envio diário.

Os temas bíblicos são convertidos em referências durante a configuração; as citações são consultadas nas fontes bíblicas existentes. Pensamentos fornecidos pelo usuário são guardados como texto, não gerados pela IA. Também é possível incluir a última ideia registrada.

Agenda e checklist são consultados novamente a cada briefing. Liturgia, santo e passagem bíblica usam cache por data; notícias usam cache de até 30 minutos. Falhas de uma fonte aparecem no respectivo item sem impedir os demais. No modo serverless, o cron externo precisa continuar chamando `/api/cron/tick`.

## Checklist de metas diárias

Tarefas são separadas dos compromissos com horário e das metas de longo prazo.

- "Anote minhas tarefas de hoje: estudar Go, treinar e ler."
- "Anote que fiz estudar Go."
- "Quais são minhas metas diárias?"
- "O que fiz ontem?"

Comandos equivalentes:

- `/tarefa Estudar Go; Treinar; Ler` — anota várias tarefas.
- `/tarefas` ou `/checklist` — lista o dia atual com marcações de conclusão.
- `/feito <nome ou ID>` — conclui uma tarefa.
- `/tarefas ontem` ou `/tarefas 2026-11-14` — consulta outro dia.

Cada dia tem seu próprio checklist. O dia seguinte começa vazio; dias anteriores permanecem no banco, inclusive com horário de conclusão. Repetir uma tarefa no mesmo dia não duplica o registro nem desfaz sua conclusão. Nomes ambíguos exigem identificação antes de marcar qualquer item.

## Consultas com resumo

"Veja meus emails e faça um resumo" retorna os emails relevantes e um parágrafo de síntese usando a mesma leitura e uma única inferência. A contagem informa a amostra consultada, não o total da caixa. Filtros como remetente e período são preservados.

`/resumo <texto>` resume o texto informado; `/resumo emails de hoje` consulta e resume emails. Consultas combinadas podem compartilhar os resultados em uma síntese final.

## Planejar o dia

Diga a atividade e a duração disponível:

- "Meu plano é estudar inglês por 30 minutos."
- "Planeje ler por meia hora."
- `/planejar estudar inglês por 30 min`
- `/planejar tarefa 12 por 30 min` — transforma uma tarefa já anotada em passos.

Sem duração, o bot pergunta antes de gerar ou registrar os passos. Pode responder "30 minutos", "meia hora", "uma hora e quinze minutos" ou "1h30". O tempo é definido pelo usuário, não pela IA.

Cada plano informa dificuldade geral, tempo por passo e um resultado verificável para marcar conclusão. Os passos entram no checklist e aparecem no briefing. O número de passos é limitado conforme a duração: sessões curtas têm poucos passos, e nenhum plano passa de oito. A soma dos tempos precisa coincidir com o orçamento escolhido, entre 1 e 480 minutos por bloco.

Todos os passos precisam ser práticos e gratuitos. Saídas que exigem pagamento, assinatura ou teste promocional são rejeitadas. Links são opcionais e limitados a um catálogo de referências públicas gratuitas. O planejamento faz uma chamada estruturada à IA; validação, registro e acompanhamento são locais. Falhas de validação não criam tarefas parciais.

Repetir um plano para a mesma atividade no mesmo dia recupera os passos existentes, preservando conclusões. Quando uma tarefa ampla é desdobrada, ela não é contada novamente junto com seus passos; a conclusão de todos os passos conclui a tarefa de origem.

## Navegação por setores

`/help`, `/ajuda`, `/menu` e `/comandos` mostram apenas um índice curto:

1. Organização do dia — `/organizar`
2. Briefing e envios — `/proatividade`
3. E-mails — `/correio`
4. Fé e oração — `/fe`
5. Ideias e pesquisa — `/conhecimento`
6. Linux e ferramentas — `/ferramentas`
7. Finanças — `/financas`
8. Perfil e sistema — `/sistema`

Os comandos detalhados ficam dentro do respectivo setor. Comandos diretos existentes continuam disponíveis. Pedidos como "ajuda com emails" ou "quais comandos de Linux?" abrem o setor sem consultar serviços externos.

## Exportar rotina e calendário em PDF

- "Quero minha rotina em PDF."
- `/pdf rotina semana` — próximos sete dias, com compromissos, rotinas e checklist.
- `/pdf agenda mes` — calendário do mês, incluindo ocorrências recorrentes.
- `/pdf agenda checklist hoje` — seleciona as informações desejadas.
- `/pdf checklist 2026-11-14` — consulta uma data registrada.
- `/pdf briefing` — exporta o briefing do dia atual.
- `/pdf ajuda` — opções de exportação.

O bot envia um arquivo PDF ao Telegram. O calendário organiza os dias e horários em tabela, com preparo e saída quando registrados. Tarefas que só possuem duração ficam separadas como atividades sem horário definido; o bot não inventa horários de início ou término.

A geração usa Go e fontes PDF padrão, sem Python ou serviços de conversão em produção. O arquivo temporário é removido depois do envio. A agenda do período é carregada em lote; não é necessário consultar o banco novamente para cada dia. Horários respeitam o fuso configurado.

## Conceitos e comandos sem sobreposição

- **Compromisso:** possui início e duração. Pode repetir em dias/horários diferentes; cada linha tem um ID. `/agenda`, `/hoje`, `/compromisso <ID> horario HH:MM`.
- **Calendário:** apenas uma visualização dos mesmos compromissos. `/calendario`, feed iCal e PDF não criam outro cadastro.
- **Tarefa:** item de checklist sem horário fixo. `/tarefas`, `/tarefa`, `/feito`.
- **Plano:** passos práticos de uma tarefa, com orçamento de tempo. `/planejar`.
- **Lembrete:** texto literal programado. `/lembrete criar 09:00 beber água`; `/lembrete <ID> pausar`, `ativar`, `excluir` ou `horario HH:MM`.
- **Automação:** executa uma ferramenta e envia o resultado atualizado. `/automacoes`; `/automacao <ID> pausar`, `ativar`, `excluir` ou `horario HH:MM`. O briefing é uma automação configurável.
- **Dia/rotina:** visão geral, não um novo tipo de cadastro. `/dia`.

Um comando de lembrete rejeita IDs de automações e vice-versa. A exclusão de um compromisso não procura outro item nas mensagens programadas quando o alvo não existe. `/limpar_lembretes` e `/limpar_automacoes` têm escopos distintos; a confirmação usa os IDs selecionados e preserva itens criados depois dela.

Os nomes antigos `/rotinas` e `/rotina` são mantidos como orientação de compatibilidade. A alteração/exclusão deve usar o tipo correto; `/apagar <ID>` e `/limpar` não escolhem uma categoria silenciosamente.

## Compromissos: duração e alterações parciais

Ao cadastrar um compromisso, informe sua duração. Se faltar, o bot guarda o rascunho e pergunta antes de criar registros. "2-3 horas", "entre 2 e 3 horas" e "30 minutos a 1 hora" usam o maior valor. "Às 18h" é início, não duração; intervalos como "das 23h às 2h" são calculados atravessando a meia-noite.

"Aula" pode ser um único grupo visual com linhas como segunda às 18h e sexta às 08:30. Alterar uma linha preserva o ID, os demais dias, duração, preparo e deslocamento que não foram modificados. Um nome com várias linhas exige identificação por dia, horário original ou ID. Alterações em lote são atômicas; um erro não deixa metade da agenda alterada. Cadastros repetidos não criam novas linhas idênticas.

Zero explícito de preparo/deslocamento é preservado. Registros antigos sem duração continuam com duração desconhecida, sem inventar uma hora. A duração vale para o término mostrado na agenda, no PDF, no iCal e no acompanhamento de conclusão. A pergunta de conclusão ocorre após o fim previsto, inclusive em ocorrências que terminam no dia seguinte.

## Transcrição antes da execução

Para mensagens de voz, arquivos de áudio e documentos de áudio, a primeira mensagem enviada após a transcrição é `Transcrição: 'texto reconhecido'`, como texto literal. Só depois o bot interpreta a intenção ou altera dados. Se não conseguir entregar essa transcrição ao Telegram, não executa o comando reconhecido.

## Capacidades e disponibilidade

`/capacidades` apresenta o catálogo real do aplicativo. `/capacidades pdf` ou perguntas como "você consegue gerar PDF?" consultam um recurso sem executá-lo. Pedidos concretos, como "gere minha rotina em PDF", mantêm o fluxo de execução.

O mesmo catálogo alimenta os prompts de classificação e análise. Ele distingue recurso local, integração configurada, dependência externa e credencial ausente, sem incluir chaves, senhas ou endereços privados. "Configurado" não significa "conexão testada". Por exemplo, IMAP permite leitura e resumo, não envio ou exclusão de emails.

## Simulação financeira: possibilidade de compra

- `/salario 5.000,00` — guarda o salário mensal.
- `/salario` — consulta o valor salvo.
- `/simular_compra 1000 2000 500` — custo do item, gastos e dívidas informados para a simulação.
- "Posso comprar um item de R$ 1000, com gastos de R$ 2000 e dívidas de R$ 500?"

O cálculo usa centavos inteiros: `saldo = salário - gastos - dívidas`. As dívidas da simulação não são gravadas como contas nem reutilizadas na próxima consulta. Contas cadastradas não são somadas automaticamente, evitando dupla contagem.

O índice tem 20 níveis: `limitar(2 × saldo / custo, 1, 20)`, com divisão inteira. Saldo menor que o custo fica no primeiro nível; saldo de 1× indica ausência de reserva para imprevistos; a partir de 2× atinge o mínimo definido; 10× ou mais atinge 20/20. A resposta mostra o índice, o rótulo e os valores usados. Não realiza compras ou pagamentos.

Se o salário não estiver salvo, o bot pergunta sem perder o custo, gastos e dívidas já informados. Valores omitidos de gastos/dívidas aparecem como zero na conta; não são estimados pela IA. O cálculo é determinístico e não depende de inferência.

## Gastos cotidianos

- Diga “Gastei quinze com almoço e dez com transporte” ou “Ontem gastei cinquenta no mercado”. A interpretação usa o provedor de IA já configurado; a aplicação valida cada item e guarda o valor em centavos inteiros.
- “Quanto gastei hoje?” e `/gastos [hoje|ontem|AAAA-MM-DD]` somam os registros do dia, sem IA. O valor é um total registrado, não o saldo bancário.
- O cadastro de gastos não altera contas a pagar nem os parâmetros de `/simular_compra`.

## Lembretes relativos

“Me lembra de estender a roupa daqui a duas horas” cria um lembrete único pelo fuso do bot, inclusive se a data mudar. O horário é arredondado para cima até o próximo minuto, se necessário. O scheduler pode recuperar lembretes únicos até duas horas após o horário, inclusive após a meia-noite. Um timeout de entrega pode deixar o envio incerto: o bot evita reenviar automaticamente nesse caso. No modo serverless, a execução continua dependendo do acionamento externo do cron.

## Atualização do banco e publicação

Este incremento adiciona a tabela `despesas` e seu índice de data na inicialização. Não exige reinicializar o banco, excluir registros ou trocar credenciais. Antes de publicar, valide em SQLite temporário e em um banco Turso de homologação separado da produção. Revise o que já está staged e selecione as mudanças que devem ir ao deploy. Após autorização para publicar, confirme o deploy da branch de produção, teste `/gastos` e um lembrete descartável e confira o acionamento do cron. Se for necessário voltar à versão anterior, a tabela nova pode permanecer no banco.

### Reset manual do banco

No chat privado do bot, diga “zera o banco de dados” ou envie `/reset_banco`. O ATLAS usa a conexão ativa, sem precisar informar URL ou credenciais. Pause o cron, copie a confirmação por texto em até cinco minutos e reative o cron ao receber a mensagem de sucesso. As rotinas padrão são restauradas no próprio reset. Use somente se o banco for dedicado ao ATLAS.

Se o bot não estiver inicializando, use o comando de manutenção local:

Use apenas em um banco **dedicado ao ATLAS**. O comando apaga todos os registros e objetos antigos do banco selecionado e recria o esquema da versão do código que executou o reset. Não altera o `.env`, o arquivo de banco em si ou o recurso Turso. Pare o bot e pause o cron antes de executar; faça uma cópia ou snapshot se quiser poder recuperar os dados.

```bash
# SQLite local (informe o caminho do arquivo existente)
go run ./cmd/reset_db -sqlite data/atlas.sqlite -confirmar

# Turso (informe apenas o host exato do TURSO_DATABASE_URL)
go run ./cmd/reset_db -turso seu-banco.turso.io -confirmar
```

Para Turso, o comando lê `TURSO_DATABASE_URL` e `TURSO_AUTH_TOKEN` do ambiente ou `.env`. Use o checkout da versão que vai rodar em seguida. Após o reset, reinicie o bot e reative o cron.

## Pedidos falados e falhas de IA

Configurações simples como "quero criar um briefing de manhã com liturgia diária, santo do dia e tudo o que tenho que fazer, todo dia às sete horas da manhã" são resolvidas localmente. O bot seleciona as fontes conhecidas e grava a composição/automação sem chamar a NLU. Repetições e exemplos de atividades, como aula e natação, não criam novos compromissos: os dados vêm da agenda do dia.

Horários aceitam algarismos e formas faladas, como "sete horas da manhã", "sete e meia" e "sete da noite". Se o pedido diário não tiver horário, a composição fica guardada enquanto o bot pergunta. Fontes que precisam de parâmetros, como notícias por tema, pensamentos e filtros de email, continuam usando a interpretação completa.

Pedidos como "penso em estudar latim, só tenho uma hora livre por dia" seguem diretamente para o gerador de passos com 60 minutos. Isso evita uma chamada separada apenas para classificar o pedido. O gerador envia instruções de sistema e uma consulta de usuário separada, conforme exigido pelo modelo.

Nas chamadas Groq estruturadas, o cliente envia JSON Object Mode e parâmetros de raciocínio compatíveis com cada modelo. Ao receber limite de uso, indisponibilidade ou falta de acesso ao modelo principal, tenta uma alternativa de produção antes do provedor NVIDIA configurado. As tentativas são limitadas; erro de autenticação não provoca rotação inútil entre modelos.

Erros preservam provedor, modelo, status HTTP e código seguro, sem registrar o corpo bruto da resposta, senhas ou chaves. Falhas do provedor não são apresentadas como exigência de o usuário encurtar a mensagem. Conteúdo de raciocínio sem resposta final não é tratado como resposta nem como comando.
