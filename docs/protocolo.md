# Protocolo VaiJunto (cliente ↔ servidor da própria empresa)

Protocolo de aplicação próprio, sobre socket TCP puro (pacote `net` do Go).
Sem HTTP, sem framework de mensageria ou RPC.

É o mesmo protocolo dos Problemas 1 e 2: os clientes motorista e passageiro
continuam conectando **somente no servidor da sua própria empresa**. A
comunicação **entre os servidores** (busca, reserva atômica e blockchain) é
feita por uma API REST separada, especificada em [`api-rest.md`](api-rest.md).

O que mudou em relação ao Problema 2:

- O usuário passa a ter um **par de chaves ECDSA**. A chave privada é gerada
  pelo cliente e fica num arquivo no computador do usuário
  (`<pasta de chaves>/<empresa>/<nome>.pem`); **nunca é enviada ao servidor**.
- No primeiro acesso, o cliente registra o usuário na **blockchain** do
  consórcio (`REGISTRAR`), informando o CPF (só o hash vai para a cadeia).
- Toda operação de **valor** (reservar, cancelar, concluir viagem) ou de
  **reputação** (avaliar, registrar ausência, denunciar) leva uma
  **transação assinada pelo cliente**. O servidor confere que o autor é o
  usuário logado, envia a transação à rede e espera ela entrar num bloco. Ele
  não consegue alterar a transação nem criá-la em nome do usuário.
- Operações novas: `REGISTRAR`, `ENVIAR_TRANSACAO`, `COMPRAR_CREDITOS`,
  `CONSULTAR_SALDO` e `CONSULTAR_REPUTACAO`.
- A busca mostra o nome e a **reputação** de cada motorista, calculados a
  partir da blockchain.

## Por que TCP, e não UDP

- **Confiabilidade e ordem importam aqui.** Uma operação como `RESERVAR`
  precisa chegar inteira e, quando o mesmo cliente manda várias operações em
  sequência (ex.: `LOGIN` depois `RESERVAR`), **na ordem** em que foram
  enviadas. TCP garante as duas coisas nativamente (entrega confiável,
  ordenada, sem duplicação). Com UDP, um datagrama pode chegar fora de ordem,
  duplicado ou nunca chegar, e cabe à aplicação detectar e corrigir isso.
- **Reimplementar isso seria retrabalho sem benefício.** Usar UDP exigiria
  um esquema próprio de confirmação, retransmissão e reordenação, que é o que
  o TCP já resolve na camada de transporte.
- **UDP se justificaria** em cenários com tolerância a perda e sensibilidade a
  atraso (streaming, jogos em tempo real), o que não é o caso de reservar
  assento ou transferir créditos.
- **Conexão persistente**: cada cliente mantém uma conexão TCP aberta durante
  toda a sessão, então o custo do handshake acontece uma vez só, no login.

## Transporte e enquadramento

- Cada mensagem é um objeto **JSON compacto** (sem quebras de linha internas).
- Cada mensagem termina com **`\n`**.
- O receptor lê até encontrar `\n` (`bufio.NewReader(conn).ReadString('\n')`)
  e considera aquilo uma mensagem completa.

Essa escolha (JSON Lines) foi preferida a um prefixo de tamanho por ser mais
simples de depurar: dá para inspecionar o tráfego com `netcat`/`telnet`.

## Fluxo de conexão

1. Cliente conecta com `net.Dial("tcp", "host:porta")`.
2. Servidor aceita a conexão e a entrega a uma goroutine dedicada; a conexão
   permanece **aberta** durante toda a sessão.
3. Primeira operação esperada: `LOGIN`. Se o usuário ainda não estiver na
   blockchain, o cliente gera as chaves, pede o CPF e envia `REGISTRAR`.
4. Depois, o cliente manda quantas operações quiser, na mesma conexão (um
   pedido, uma resposta, cada vez).
5. Desconexão: o servidor detecta o erro na leitura e encerra **só aquela
   goroutine**.
6. Mensagem malformada: o servidor responde com `"ok": false` e um `erro`, e
   continua atendendo normalmente.

## Envelope

Todo pedido (cliente → servidor):

```json
{"tipo": "NOME_DA_OPERACAO", "id": "opcional", "dados": { ... }}
```

Toda resposta (servidor → cliente):

```json
{"tipo": "NOME_DA_OPERACAO", "id": "opcional", "ok": true, "erro": "", "dados": { ... }}
```

## Transação assinada

As operações de valor e de reputação carregam uma transação no formato da
blockchain (pacote `internal/blockchain`):

```json
{
  "id": "9d2353d5e6af...",
  "tipo": "AVALIACAO",
  "chave_publica": "3059301306072a86...",
  "timestamp": 1764686718000,
  "dados": {"bloqueio": "7ac47b31...", "avaliado": "071cd09c...", "nota": 4},
  "assinatura": "3045022100..."
}
```

- `id` = SHA-256 de `tipo`, `chave_publica`, `timestamp` e `dados`.
- `assinatura` = assinatura ECDSA (P-256) do `id` com a chave privada do
  autor. Qualquer alteração em qualquer campo muda o `id` e invalida a
  assinatura.
- O **endereço** do autor é derivado da chave pública (20 primeiros bytes do
  SHA-256, em hexadecimal). Saldo e reputação ficam presos ao endereço.

Os valores são em **centavos** de crédito (inteiros), para evitar erros de
arredondamento.

## Operações

| Operação | Quem usa | Requer | Transação assinada |
|---|---|---|---|
| `LOGIN` | motorista e passageiro | — | — |
| `REGISTRAR` | motorista e passageiro | login | `REGISTRO` (a empresa coassina) |
| `PUBLICAR_CARONA` | motorista | registro | — |
| `LISTAR_CARONAS` | motorista e passageiro | — | — |
| `CONSULTAR_PASSAGEIROS` | motorista | login, dono da carona | — |
| `CANCELAR_CARONA` | motorista | registro | `CANCELAMENTO_CARONA` |
| `BUSCAR_ITINERARIOS` | passageiro | — | — |
| `RESERVAR` | passageiro | registro | `BLOQUEIO` |
| `LISTAR_MINHAS_RESERVAS` | passageiro | login | — |
| `CANCELAR_RESERVA` | passageiro | registro | `CANCELAMENTO` |
| `ENVIAR_TRANSACAO` | motorista e passageiro | registro | `LIBERACAO`, `AVALIACAO`, `AUSENCIA` ou `DENUNCIA` |
| `COMPRAR_CREDITOS` | motorista e passageiro | registro | `DEPOSITO` (assinada pela empresa) |
| `CONSULTAR_SALDO` | motorista e passageiro | registro | — |
| `CONSULTAR_REPUTACAO` | motorista e passageiro | — | — |

As operações que gravam uma transação só respondem depois que ela **entra
num bloco** (até 20 s de espera). Se a rede recusar a transação (por exemplo,
saldo insuficiente ou avaliação de quem não viajou), `erro` traz o motivo
dado pelas regras da cadeia.

### `LOGIN`

Pedido `dados`: `{"nome": "Maria", "senha": "qualquercoisa"}`
Resposta `dados`: `{"empresa": "vaijunto", "registrado": true, "endereco": "4012422e..."}`

A senha continua sendo da empresa (autonomia de cada empresa sobre os seus
usuários): quem usa um nome pela primeira vez cria a senha. O login não dá
poder sobre o dinheiro: as operações de valor exigem a assinatura com a chave
privada, que o servidor não tem. O nome não pode conter `/` nem `@`.

### `REGISTRAR`

Pedido `dados`: `{"transacao": <REGISTRO assinado pelo usuário>}`, com
`dados` da transação `{"nome": "Maria", "empresa": "vaijunto", "documento": "<SHA-256 do CPF>"}`.
Resposta `dados`: `{"bloco": 5, "endereco": "4012422e..."}`

O servidor confere que o nome é o do usuário logado e a empresa é a dele,
**coassina** a transação com a chave da empresa (atestando que conferiu o
documento) e a envia à rede. O hash do CPF identifica a **pessoa**: se a
mesma pessoa criar uma conta noutra empresa, o histórico dela continua ligado
à nova conta, e não há como apagar o passado migrando de empresa.

### `PUBLICAR_CARONA`

Pedido `dados`:
```json
{
  "rota": ["Salvador", "Vitoria da Conquista"],
  "data": "20/12/2026",
  "preco_por_trecho": [50],
  "assentos_por_trecho": [2]
}
```
Resposta `dados`: `{"carona_id": "vaijunto-C1"}`

A carona guarda o **endereço** do motorista na blockchain: é para ele que vai
o pagamento dos trechos. `preco_por_trecho` e `assentos_por_trecho` têm um
valor por trecho; o preço de cada trecho precisa ser positivo.

### `LISTAR_CARONAS`

Pedido `dados`: `{}`
Resposta `dados`:
```json
{"caronas": [{"id": "vaijunto-C1", "empresa": "vaijunto", "motorista": "Joao@vaijunto",
  "rota": ["Salvador", "Vitoria da Conquista"], "data": "20/12/2026",
  "preco_por_trecho": [50], "assentos_livres": [2]}]}
```

Lista as caronas ativas de **todo o consórcio**. O nome do motorista vem do
registro dele na blockchain (`nome@empresa`).

### `CONSULTAR_PASSAGEIROS`

Pedido `dados`: `{"carona_id": "vaijunto-C1"}`
Resposta `dados`:
```json
{"passageiros": [{"passageiro": "Maria (rotasul)", "trecho_inicio": 0, "trecho_fim": 0,
  "endereco": "2e2c869a...", "bloqueio": "7ac47b31...", "situacao": "aberto"}]}
```

Só o motorista dono da carona consulta. Para cada passageiro aparecem o
endereço e o pagamento dele na blockchain (`aberto`, `liberado` ou
`cancelado`), usados para pedir a liberação do pagamento, registrar ausência,
avaliar ou denunciar.

### `CANCELAR_CARONA`

Pedido `dados`: `{"carona_id": "vaijunto-C1", "transacao": <CANCELAMENTO_CARONA>}`
com `dados` da transação `{"carona_id": "vaijunto-C1", "data": "20/12/2026"}`.
Resposta `dados`: `{}`

Primeiro o cancelamento entra na cadeia: a rede **devolve integralmente** os
créditos de todo itinerário que usava a carona e registra a ocorrência na
reputação do motorista (como cancelamento tardio, se for no dia da viagem).
Depois a carona é desativada e os coordenadores das reservas afetadas são
avisados, como no P2.

### `BUSCAR_ITINERARIOS`

Pedido `dados`: `{"origem": "Salvador", "destino": "Montes Claros", "data": "20/12/2026"}`
Resposta `dados`:
```json
{"itinerarios": [{"itens": [{
    "empresa": "vaijunto", "carona_id": "vaijunto-C1", "trecho_inicio": 0, "trecho_fim": 0,
    "origem": "Salvador", "destino": "Feira de Santana", "preco": 20,
    "motorista": "cc89cc32...", "data": "20/12/2026", "motorista_nome": "Joao@vaijunto",
    "reputacao": {"avaliacoes": 3, "media": 4, "ausencias": 0, "cancelamentos_tardios": 0,
                  "caronas_canceladas": 0, "denuncias": 0, "contas": 1}
  }], "preco": 20}], "altura": 15}
```

`altura` é o índice do último bloco da cadeia no momento da busca, usado
pelo cliente para definir a validade do bloqueio (ver `RESERVAR`).

A busca é a do P2: o servidor junta as suas caronas com as de cada vizinho
(`GET /caronas`, em paralelo, com timeout), monta um grafo de cidades e faz
uma DFS de origem a destino, limitada a 6 trechos e 10 itinerários,
ordenados pelo preço e, no empate, pelo menor número de trocas de motorista.
A reputação de cada motorista é calculada a partir da cópia local da
blockchain: o passageiro sabe de onde a nota veio e que ninguém a editou.

Comparação de cidade e data é **texto exato** (maiúsculas e acentos importam).

### `RESERVAR`

Pedido `dados`: `{"bloqueio": <BLOQUEIO assinado pelo passageiro>}`, com
`dados` da transação:
```json
{
  "data": "20/12/2026",
  "valido_ate": 45,
  "itens": [{"empresa": "vaijunto", "carona_id": "vaijunto-C1", "trecho_inicio": 0, "trecho_fim": 0,
             "origem": "Salvador", "destino": "Feira de Santana", "motorista": "cc89cc32...", "valor": 2000}]
}
```
Resposta `dados`: `{"reserva_id": "vaijunto-R1", "bloqueio": "7ac47b31..."}`

O cliente monta o bloqueio a partir do itinerário escolhido na busca e o
assina. O bloqueio **compromete os créditos do itinerário inteiro** e diz
para qual motorista vai o valor de cada trecho. `valido_ate` é o último bloco
em que o pagamento pode entrar: o cliente usa a `altura` devolvida pela busca
mais 30 blocos.

A reserva continua **atômica**: os assentos são preparados em todas as
empresas (cada dona confere se o motorista, o valor e a data do trecho são
os da carona) e, só se todas aceitarem, o bloqueio é enviado à rede. A
reserva é confirmada quando o bloqueio entra num bloco; se ele for recusado
(saldo insuficiente, por exemplo) ou a cadeia passar de `valido_ate` sem ele, a reserva
é abortada e os assentos são devolvidos. Detalhes em [`api-rest.md`](api-rest.md).

### `LISTAR_MINHAS_RESERVAS`

Pedido `dados`: `{}`
Resposta `dados`:
```json
{"reservas": [{"id": "vaijunto-R1", "bloqueio": "7ac47b31...", "situacao": "aberto", "total": 2000,
  "itens": [{"empresa": "vaijunto", "carona_id": "vaijunto-C1", "trecho_inicio": 0, "trecho_fim": 0,
             "origem": "Salvador", "destino": "Feira de Santana", "preco": 20,
             "motorista": "cc89cc32...", "motorista_nome": "Joao@vaijunto"}]}]}
```

`situacao` é a do pagamento na blockchain: `aberto` (créditos
comprometidos), `liberado` (motoristas pagos) ou `cancelado`.

### `CANCELAR_RESERVA`

Pedido `dados`: `{"reserva_id": "vaijunto-R1", "transacao": <CANCELAMENTO>}`
com `dados` da transação `{"bloqueio": "7ac47b31..."}`.
Resposta `dados`: `{}`

A **rede** aplica a regra de cancelamento do consórcio, e não o servidor que
recebeu o pedido:

| Quando | Devolução ao passageiro | Efeito na reputação |
|---|---|---|
| Antes do dia da viagem | 100% | — |
| No dia da viagem | 50% (os outros 50% vão para os motoristas, proporcionalmente) | cancelamento tardio |
| Depois do dia da viagem | não é permitido | — |

O "dia" é o do bloco que registra o cancelamento, no fuso do consórcio
(UTC−3). Depois que o cancelamento entra na cadeia, os assentos são
liberados em todas as empresas, como no P2.

### `ENVIAR_TRANSACAO`

Pedido `dados`: `{"transacao": <transação assinada>}`
Resposta `dados`: `{"bloco": 12}`

Aceita os tipos que não mexem em assentos:

| Tipo | `dados` | Quem assina | Regra da rede |
|---|---|---|---|
| `LIBERACAO` | `{"bloqueio": "..."}` | passageiro, ou um motorista do itinerário | Paga **todos** os motoristas na mesma transação. O motorista só pode liberar depois do dia da viagem |
| `AVALIACAO` | `{"bloqueio", "avaliado", "nota", "comentario"}` | passageiro ou motorista | Viagem concluída (pagamento liberado); só o outro lado da viagem; nota de 1 a 5; uma vez por avaliado |
| `AUSENCIA` | `{"bloqueio": "..."}` | motorista do itinerário | A partir do dia da viagem; reserva não cancelada; uma vez por motorista |
| `DENUNCIA` | `{"bloqueio", "denunciado", "motivo"}` | participante da reserva | Só o outro lado da reserva; motivo obrigatório; uma vez por denunciado |

### `COMPRAR_CREDITOS`

Pedido `dados`: `{"valor": 100.00}`
Resposta `dados`: `{"bloco": 7}`

O pagamento em dinheiro é feito à empresa (fora do sistema), e a empresa
emite os créditos com uma transação `DEPOSITO` assinada pela **chave dela**.
A emissão fica pública: qualquer participante pode auditar quanto cada
empresa emitiu e para quem. Uma empresa só emite créditos para os próprios
usuários.

### `CONSULTAR_SALDO`

Pedido `dados`: `{}`
Resposta `dados`: `{"endereco": "4012422e...", "livre": 8000, "bloqueado": 2000}`

`livre` são os créditos disponíveis; `bloqueado` são os comprometidos em
reservas ainda não concluídas.

### `CONSULTAR_REPUTACAO`

Pedido `dados`: `{"usuario": "Joao@vaijunto"}` (ou o endereço)
Resposta `dados`:
```json
{"usuario": "Joao@vaijunto", "endereco": "cc89cc32...",
 "resumo": {"avaliacoes": 3, "media": 4, "ausencias": 0, "cancelamentos_tardios": 0,
            "caronas_canceladas": 0, "denuncias": 0, "contas": 1},
 "ocorrencias": [{"tipo": "avaliacao", "nota": 5, "autor": "Maria@rotasul",
                  "detalhe": "", "bloco": 8, "horario": "02/12/2026 14:25:18"}]}
```

O histórico é o da **pessoa** (todas as contas com o mesmo CPF), e cada
ocorrência mostra quem a originou e em que bloco está.

## Concorrência

Dentro de cada empresa, o estado das caronas, reservas e participações vive
atrás de **um único `sync.Mutex`**, como nos problemas anteriores. A cópia
da blockchain tem um mutex próprio (no nó). Nenhuma chamada de rede é feita
com um desses mutex travados.

## Confiabilidade

- **Queda abrupta de cliente**: encerra só a goroutine daquela conexão.
- **Timeout de socket**: 1 hora de inatividade fecha a conexão.
- **Queda do cliente no meio de uma operação**: a reserva ou a transação
  continua sendo processada; o resultado aparece em `LISTAR_MINHAS_RESERVAS`
  ou em `CONSULTAR_SALDO` na próxima conexão.
- **Chave privada noutro computador**: basta copiar o arquivo
  `<pasta de chaves>/<empresa>/<nome>.pem` para a mesma posição na pasta de
  chaves do outro computador. Sem o arquivo, o usuário ainda faz consultas,
  mas não consegue assinar operações.
