# API REST entre os servidores do consórcio

Cada empresa oferece esta API às demais na sua porta HTTP (padrão `9090`). Os
clientes motorista e passageiro **não** usam esta API: eles falam só com o
servidor da própria empresa, pelo protocolo TCP descrito em
[`protocolo.md`](protocolo.md).

Cada servidor também é um **nó da blockchain** do consórcio. A API tem dois
grupos de rotas:

- as do Problema 2, para a busca de caronas e a reserva atômica dos
  assentos (*two-phase commit*);
- as do nó (`/ledger/...`), para trocar transações e blocos e baixar a
  cadeia de um vizinho.

Tudo implementado com a biblioteca padrão do Go (`net/http`, `crypto/ecdsa`,
`crypto/sha256`), sem frameworks.

## Convenções

- Corpo das requisições e respostas em **JSON**.
- Todo erro tem o corpo `{"erro": "mensagem legível"}`.
- **Relógio de Lamport**: toda requisição e toda resposta levam o cabeçalho
  `X-Relogio-Lamport`. Ao receber, `relógio = max(relógio, recebido) + 1`.
- **Empresa de origem**: toda requisição leva `X-Empresa: <id>`. O nó usa
  esse cabeçalho para saber de quem baixar a cadeia quando recebe um bloco
  que não se encaixa na sua.
- **Timeout**: 2 s por requisição (15 s para baixar a cadeia inteira). Sem
  resposta, a empresa é tratada como indisponível naquele momento.
- **Identificadores**: carona `"<empresa>-C<n>"`, reserva `"<empresa>-R<n>"`;
  transações e blocos são identificados pelo hash SHA-256 (64 caracteres
  hexadecimais).
- **Idempotência**: todas as operações sobre participações, reservas,
  transações e blocos podem ser repetidas sem efeito extra.

## Recursos

| Método e caminho | Uso |
|---|---|
| `GET /status` | Identificação e verificação de vida (heartbeat a cada 5 s) |
| `GET /caronas[?data=DD/MM/AAAA]` | Caronas ativas da empresa, para a busca distribuída |
| `PUT /participacoes/{id}` | **Fase 1**: segurar os assentos da reserva `{id}` |
| `POST /participacoes/{id}/confirmar` | **Fase 2**: tornar definitiva |
| `POST /participacoes/{id}/abortar` | **Fase 2**: desfazer e devolver os assentos |
| `POST /participacoes/{id}/cancelar` | Cancelar uma participação confirmada |
| `GET /reservas/{id}` | Decisão do coordenador sobre a reserva |
| `POST /reservas/{id}/preempcao` | Reserva com precedência pede que `{id}` ceda o assento |
| `POST /reservas/{id}/invalidacao` | Uma carona da reserva foi cancelada pelo motorista |
| `GET /auditoria` | Fotografia do estado (usada pelos testes) |
| `GET /ledger/resumo` | Altura, peso e topo da cadeia do nó |
| `GET /ledger/cadeia` | A cadeia inteira, desde o bloco gênese |
| `POST /ledger/transacoes` | Transação nova, repassada por um vizinho |
| `POST /ledger/blocos` | Bloco novo, assinado por um vizinho |
| `POST /admin/adulterar` | **Só com `-permitir-adulteracao`**: o nó adultera o próprio histórico (demonstração) |

---

## Parte 1: reserva atômica dos assentos

### `GET /caronas`

```json
{"empresa": "rotasul", "caronas": [{"id": "rotasul-C1", "motorista": "cc89cc32...",
  "rota": ["Feira de Santana", "Vitoria da Conquista"], "data": "20/12/2026",
  "preco_por_trecho": [60], "assentos_livres": [3]}]}
```
`motorista` é o **endereço** do motorista na blockchain (público), e não o
nome: o passageiro precisa dele para assinar o pagamento do trecho.

### `PUT /participacoes/{id}` (fase 1: preparar)

```json
{
  "coordenador": "vaijunto", "passageiro": "Maria", "relogio": 42,
  "bloqueio": "7ac47b31...", "valido_ate": 45,
  "itens": [{"empresa": "rotasul", "carona_id": "rotasul-C1", "trecho_inicio": 0, "trecho_fim": 0,
             "preco": 60, "motorista": "cc89cc32...", "data": "20/12/2026"}]
}
```

Antes de segurar os assentos, o dono do trecho confere o que o passageiro
assinou no bloqueio: **o motorista, o valor e a data** de cada item têm de
ser os da carona. Assim nenhum passageiro paga menos do que o preço nem
desvia o pagamento para outro endereço. `bloqueio` e `valido_ate` ficam
guardados na participação, para o participante poder consultar a cadeia.

| Código | Quando |
|---|---|
| `200 OK` | Assentos segurados (ou pedido repetido) |
| `400 Bad Request` | Carona inexistente, intervalo inválido, motorista/valor/data que não conferem |
| `409 Conflict` | Sem assento, ou a reserva já tinha sido abortada nesta empresa |

As demais rotas da fase 2 (`confirmar`, `abortar`, `cancelar`) e as de
reserva (`GET /reservas/{id}`, `preempcao`, `invalidacao`) funcionam como no
Problema 2, com uma mudança na preempção (ver abaixo).

### Reserva de um itinerário com trechos de empresas diferentes

O 2PC do Problema 2 continua cuidando dos **assentos**; a blockchain cuida do
**dinheiro**. O ponto de decisão passou a ser a entrada do bloqueio na cadeia.

```mermaid
sequenceDiagram
    autonumber
    actor P as Passageiro
    participant V as vaijunto (coordenador)
    participant R as rotasul
    participant BC as Blockchain (todos os nós)

    P->>P: assina BLOQUEIO (trechos, motoristas, valores, válido até o bloco N)
    P->>V: RESERVAR (TCP) com o BLOQUEIO
    V->>BC: simula o BLOQUEIO no estado atual (tem saldo?)
    V->>V: cria vaijunto-R7 "preparando" (grava, com o BLOQUEIO)

    par Fase 1: preparar
        V->>V: segura o trecho local
    and
        V->>R: PUT /participacoes/vaijunto-R7 (itens, bloqueio, valido_ate)
        R->>R: confere motorista/valor/data e segura o assento
        R-->>V: 200 OK
    end

    V->>V: marca "bloqueio enviado" (grava): a partir daqui a cadeia decide
    V->>BC: submete o BLOQUEIO (repassado a todos os nós)
    BC-->>V: BLOQUEIO entrou no bloco #N (créditos comprometidos)
    V->>V: reserva "confirmada" (grava)

    par Fase 2: confirmar
        V->>R: POST /participacoes/vaijunto-R7/confirmar
    end
    V-->>P: ok, reserva vaijunto-R7
```

Se algum participante recusar, o bloqueio **nem é enviado** e a reserva é
abortada como no P2. Se o bloqueio for recusado pela rede (saldo gasto em
outra reserva, por exemplo) ou se a cadeia passar do bloco `valido_ate`
(mais uma margem de 2 blocos) sem registrá-lo, a reserva também é abortada.
Como a cadeia rejeita um bloqueio depois do bloco `valido_ate`, a partir daí
é certo que ele não entra mais.

A validade é medida em **altura da cadeia**, e não em horário: a busca
devolve a altura atual e o cliente assina "válido até a altura atual + 30
blocos". A altura é a mesma para todos os nós e não depende do relógio de
nenhuma máquina, no mesmo espírito do relógio de Lamport. Se a rede parar
(sem maioria de empresas ativas), a cadeia não avança e a decisão fica
pendente: o passageiro recebe o aviso de que a reserva será decidida quando
a rede voltar, e os assentos continuam segurados até lá. Assim o passageiro nunca fica com assentos sem pagamento nem com
créditos comprometidos sem assentos.

**Preempção.** Uma reserva mais antiga (Lamport) só toma o assento de uma
mais nova enquanto esta **ainda não enviou o bloqueio**. Depois do envio, o
pagamento pode entrar na cadeia a qualquer momento, e abortar a reserva
deixaria créditos presos: nesse caso, quem desiste é a mais antiga (recebe
`409`, sem espera, mantendo a ausência de deadlock).

---

## Parte 2: a blockchain

### Bloco

```json
{
  "indice": 14,
  "timestamp": 1764686718000,
  "hash_anterior": "0a39dd68beb7...",
  "transacoes": [ ... ],
  "validador": "rotasul",
  "hash": "5f1e...",
  "assinatura": "3045..."
}
```

- `hash` = SHA-256 de `indice`, `timestamp`, `hash_anterior`, a lista dos IDs
  das transações e `validador`. Como cada ID já é o hash do conteúdo da
  transação, o hash do bloco protege tudo.
- `assinatura` = ECDSA do `hash` com a chave da empresa validadora.
- O **bloco gênese** (índice 0) é derivado de `rede/genesis.json`, que lista
  as empresas e as suas chaves públicas. O `hash_anterior` do gênese é o hash
  desse arquivo, o que amarra a cadeia inteira à lista de empresas.

### Consenso: Prova de Autoridade (PoA)

- Só as empresas do gênese assinam blocos.
- **Rodízio**: o bloco de índice *i* é "da vez" da empresa na posição
  *i mod N*. Ela assina depois de `-intervalo-bloco` (padrão 1 s) se houver
  transações pendentes. Se ela estiver fora do ar, a próxima apta assina
  **fora da vez**, depois de esperar um intervalo a mais por posição.
- **Alternância**: uma empresa não assina se assinou algum dos últimos
  ⌊N/2⌋ blocos. Com 3 empresas, nunca dois blocos seguidos. Por isso uma
  empresa sozinha não faz a cadeia avançar: são necessárias pelo menos
  ⌊N/2⌋ + 1 empresas ativas (2 de 3). Com 2 empresas fora do ar, a rede para
  de registrar transações, mas não aceita nada inválido.
- **Escolha da cadeia**: vale a de **maior peso** (bloco na vez = 2, fora da
  vez = 1). Em empate, cada nó mantém a sua; o próximo bloco desempata.
- **Reorganização**: ao adotar outra cadeia, as transações dos blocos
  descartados que não estão na nova voltam para a fila, e nenhuma operação
  legítima se perde.

### Validação de um bloco (todos os nós, sempre)

Na ordem:
1. índice e `hash_anterior` ligam com o bloco anterior;
2. `hash` corresponde ao conteúdo;
3. `validador` é uma empresa do gênese e a `assinatura` é dela;
4. horário depois do bloco anterior e não mais que 10 min no futuro;
5. regra de alternância;
6. cada transação: o ID corresponde ao conteúdo, a assinatura é do autor e as
   **regras de negócio** valem (saldo, quem pode liberar, regra de
   cancelamento, quem pode avaliar...).

### `GET /ledger/resumo`

```json
{"empresa": "rotasul", "altura": 14, "peso": 28, "topo": "0a39dd68beb7..."}
```
Consultado a cada 3 s por cada vizinho: quem tem peso menor baixa a cadeia
de quem tem peso maior. É assim que um nó que voltou de uma queda se atualiza.

### `GET /ledger/cadeia`

A lista de blocos, do gênese ao topo. Quem a recebe **revalida tudo** desde
o gênese antes de usá-la.

### `POST /ledger/transacoes`

Corpo: uma transação. O nó a confere contra o estado (cadeia + pendentes) e
a coloca na fila. `200 OK`, ou `409` com o motivo da recusa.

### `POST /ledger/blocos`

Corpo: um bloco.

| Situação | Resposta |
|---|---|
| Bloco íntegro que continua o topo e passa na validação | anexado, `200 OK` |
| Bloco já conhecido | `200 OK` |
| Bloco com conteúdo que não confere (transação alterada, hash errado) | `409` com o motivo |
| Bloco que não se encaixa no topo | o nó baixa a cadeia de quem enviou (`X-Empresa`), revalida tudo e a adota só se for válida e mais pesada; senão `409` com o motivo |

### `POST /admin/adulterar` (demonstração)

Corpo: `{"modo": "valor" | "recalcular" | "apagar", "bloco": 0}` (0 = o mais
recente com uma transação adequada). O nó altera o próprio histórico, em
memória e em disco, e envia o bloco adulterado a todos os vizinhos.
Resposta: `{"descricao": "...", "vizinhos": {"http://...": "REJEITOU: ..."}}`.

| Modo | O que o nó faz | Por que os outros rejeitam |
|---|---|---|
| `valor` | troca um valor numa transação e não refaz nada | o ID da transação não corresponde mais ao conteúdo |
| `recalcular` | troca o valor e refaz o ID, os hashes e as assinaturas dos blocos com a própria chave | a assinatura da transação não é do autor (o nó não tem a chave do usuário); e o nó não pode assinar os blocos das outras empresas |
| `apagar` | remove uma transação e refaz hashes e assinaturas | o nó passa a "assinar" blocos seguidos (alternância), ou a cadeia não tem mais peso que a original |

O próprio nó adulterado relê e revalida o histórico gravado em disco a cada
`-verificacao` (padrão 10 s). Ao encontrar o bloco adulterado, descarta-o
junto com todos os seguintes e baixa a cadeia correta dos vizinhos, sem
intervenção manual. A adulteração manual de um arquivo em
`/dados/<empresa>/blocos/` é detectada do mesmo jeito.

---

## Falhas e recuperação

| Situação | O que acontece |
|---|---|
| Participante não responde na fase 1 | Coordenador aborta (timeout de 2 s); o bloqueio nem é enviado |
| Coordenador cai **antes** de enviar o bloqueio | Ao voltar, aborta a reserva (nenhum crédito foi comprometido) e avisa os participantes |
| Coordenador cai **depois** de enviar o bloqueio | Ao voltar, reenvia o bloqueio e espera a cadeia: se ele está num bloco, confirma; se a cadeia passou do bloco `valido_ate` sem ele, aborta |
| Participante com prazo vencido (padrão 10 s) | Consulta **a própria cadeia**: bloqueio num bloco → confirma; cadeia passou de `valido_ate` + 2 blocos sem ele → aborta. Só se ainda não der para saber, pergunta `GET /reservas/{id}` ao coordenador |
| Participante cai depois de preparar | Ao voltar, recarrega a participação e recebe a decisão pelo reenvio do coordenador, ou a descobre pela cadeia |
| Um nó cai | Os outros continuam assinando blocos (fora da vez, quando é a vez dele). Ao voltar, ele revalida o próprio disco e baixa os blocos que faltam |
| Um nó adultera o histórico | Os outros rejeitam; ele próprio detecta e se corrige (ver acima) |
| Duas empresas fora do ar (de 3) | A cadeia não avança (alternância): reservas e pagamentos são recusados por tempo esgotado, nada inválido é aceito |

**Mudança em relação ao P2**: no P2, se o coordenador caísse entre os votos
e a decisão, os participantes ficavam bloqueados até ele voltar (limitação do
*two-phase commit*). Agora a decisão é a entrada do bloqueio na cadeia, que
todos os nós enxergam: o participante decide sozinho, com segurança, sem
depender do coordenador.

## Relógio físico

A ordem das transações e o consenso não usam o relógio das máquinas: quem
veio primeiro é dado pela posição na cadeia, e a validade do bloqueio é
medida em blocos. O relógio físico só entra para saber **o dia** do bloco,
porque a regra de cancelamento do consórcio é definida em dias ("no dia da
viagem"). Cada nó usa o horário gravado no bloco, e não o próprio relógio,
então todos aplicam a regra do mesmo jeito. Para que uma empresa não grave
uma data falsa e manipule a regra, um bloco com horário anterior ao do bloco
anterior, ou mais de 10 minutos no futuro, é rejeitado. Diferenças de alguns
minutos entre as máquinas não afetam nada.
