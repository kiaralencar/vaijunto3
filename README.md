# VaiJunto: consórcio de caronas com Blockchain

Sistema de caronas compartilhadas em que várias empresas (vaijunto, rotasul e
caminhonorte) formam um consórcio. Um passageiro cadastrado em qualquer
empresa monta viagens combinando trechos de caronas publicadas nas outras, e
a reserva de todos os trechos é confirmada de forma atômica.

Nesta versão, o **dinheiro e a conduta dos usuários deixam de pertencer a
qualquer empresa**: créditos, pagamentos, cancelamentos, avaliações,
ausências e denúncias ficam registrados numa **blockchain** mantida em
conjunto pelas empresas, de forma descentralizada e à prova de adulteração. A
rede é permissionada: só as empresas do consórcio validam blocos, e todo o
histórico pode ser consultado por qualquer participante.

Projeto da disciplina TEC502 (MI Concorrência e Conectividade, UEFS),
Problema 3.

<details>
<summary><b>O que o sistema faz</b></summary>


- **Moeda digital (créditos)**: o passageiro compra créditos da sua empresa,
  que os emite na blockchain; o ledger registra a posse e cada movimentação
  dos créditos e impede o gasto duplo.
- **Pagamento comprometido na reserva**: ao confirmar a reserva, os créditos
  do itinerário inteiro ficam bloqueados; só são liberados aos motoristas
  quando a viagem é concluída, **todos de uma vez**, mesmo que sejam de
  empresas diferentes.
- **Cancelamento aplicado pela rede**: a devolução é calculada pelas regras
  que todos os nós executam, e não pelo servidor que recebeu o pedido.
- **Reputação pública e permanente**: avaliações (nota de 1 a 5), ausências no
  embarque, cancelamentos tardios e denúncias ficam ligados à **pessoa** (pelo
  hash do CPF), e não à empresa. Nenhuma empresa consegue apagar ou editar um
  registro, e trocar de empresa não apaga o passado.
- **Autoria garantida**: toda operação de valor ou de reputação é assinada com
  a chave privada do usuário, que fica no computador dele. Ninguém gasta
  créditos alheios, reserva em nome de outro ou avalia sem ter viajado.
- **Auditoria independente**: qualquer participante baixa a cadeia de
  qualquer nó e revalida tudo sozinho, sem confiar em nenhuma empresa.
- **Tolerância a falhas e a adulteração**: a rede continua com parte dos nós
  fora do ar e rejeita, sem intervenção manual, um nó que adultere o próprio
  histórico.

</details>

<details>
<summary><b>Arquitetura</b></summary>


![Arquitetura](docs/diagrama3.png)

O diagrama completo está em [`docs/diagrama3.pdf`](docs/diagrama3.pdf)
(página 1: arquitetura; página 2: reserva com pagamento).

- Cada empresa roda **um contêiner**, numa máquina própria. O contêiner tem o
  servidor da empresa, que também é **o nó da blockchain** dela.
- **Porta 8080 (TCP)**: clientes motorista e passageiro da própria empresa
  ([`docs/protocolo.md`](docs/protocolo.md)).
- **Porta 9090 (HTTP)**: API REST entre as empresas, para a busca, a reserva
  atômica e a troca de transações e blocos
  ([`docs/api-rest.md`](docs/api-rest.md)).
- Cada nó guarda **uma cópia completa da cadeia**. Não há servidor central nem
  banco compartilhado.
- Toda a implementação usa a biblioteca padrão do Go (`net`, `net/http`,
  `crypto/ecdsa`, `crypto/sha256`), sem frameworks.
- Cada empresa opera o seu próprio nó. A lista de empresas autorizadas e as
  suas chaves públicas ficam no `genesis.json`, que é o mesmo em todos os nós.
- A blockchain é uma implementação própria em Go, e não uma plataforma como
  Ethereum ou Hyperledger Fabric. A escolha permite reaproveitar o servidor do
  consórcio já existente, rodar cada empresa num único contêiner leve e
  controlar e explicar cada regra de validação. Plataformas prontas exigiriam
  vários contêineres por empresa e configuração extensa, sem acrescentar
  garantias necessárias a um consórcio de empresas conhecidas.

</details>

<details>
<summary><b>Conceitos que garantem a segurança</b></summary>


| Conceito | Como é usado | O que garante |
|---|---|---|
| **Hash (SHA-256)** | Cada transação é identificada pelo hash do seu conteúdo; o hash do bloco cobre o cabeçalho e os IDs das transações | Qualquer alteração, por menor que seja, muda o hash e é detectada |
| **Encadeamento** | Cada bloco guarda o hash do bloco anterior; o bloco 0 (gênese) guarda o hash da configuração do consórcio | Alterar um bloco antigo quebra a ligação com todos os seguintes |
| **Assinatura digital (ECDSA P-256)** | O usuário assina as suas transações; a empresa assina os blocos que produz e os créditos que emite | Autoria: só o dono da chave privada produz a assinatura; o servidor da empresa não tem a chave dos usuários |
| **Endereço** | 20 primeiros bytes do hash da chave pública | Saldo e reputação ligados à chave, não à empresa |
| **Consenso por Prova de Autoridade (PoA)** | Só as empresas do gênese assinam blocos, em rodízio; nenhuma assina dois blocos seguidos (com 3 empresas); vale a cadeia de maior peso | Uma empresa sozinha não consegue reescrever nem fazer avançar a cadeia: é preciso a maioria ativa |
| **Validação por todos os nós** | Cada nó revalida cada bloco: ligação, hash, assinatura do bloco, alternância, assinatura de cada transação e regras de negócio | Nenhum nó precisa confiar nos outros; um bloco inválido é rejeitado por todos |
| **Regras de negócio na validação** | Saldo, quem pode liberar o pagamento, regra de cancelamento, quem pode avaliar, registros únicos | Fazem o papel de contrato inteligente: a regra é aplicada pela rede, e uma empresa que a aplique diferente tem o bloco rejeitado |
| **Identidade pela pessoa** | O registro leva o hash do CPF, coassinado pela empresa que conferiu o documento | Trocar de empresa não apaga o histórico |
| **Relógio lógico** | A ordem das transações é a posição na cadeia; a validade do pagamento é medida em blocos | Não depende de relógios sincronizados (o relógio físico só é usado para saber o dia, porque a regra de cancelamento é definida em dias) |

### Consenso e disponibilidade

A ordem das transações é a ordem em que aparecem na cadeia: cada bloco aponta
para o anterior, e todos os nós guardam a mesma sequência. Se dois nós
chegarem a cadeias diferentes (por exemplo, quando dois blocos são assinados
ao mesmo tempo), vale a de maior peso (bloco assinado na vez = 2, fora da
vez = 1), e o bloco seguinte desfaz o empate.

Como uma empresa não assina dois blocos dentro da janela de ⌊N/2⌋ blocos, a
cadeia precisa de ⌊N/2⌋ + 1 empresas ativas para avançar. Com 3 empresas, a
rede continua funcionando com **uma empresa fora do ar**: as outras duas se
alternam, assinando fora da vez quando a vez é da que caiu.

Quando um nó volta a operar, ele revalida os blocos gravados no próprio
disco, compara a sua cadeia com a dos vizinhos (a cada 3 segundos) e baixa os
blocos que perdeu. As reservas que estavam em andamento na queda são
decididas pela própria cadeia: confirmadas se o pagamento entrou num bloco,
abortadas se não entrou.

### Créditos e saldos

O sistema usa o **modelo de contas**: cada endereço tem um saldo, como uma
conta bancária. O saldo não fica gravado em lugar nenhum: é recalculado
reaplicando, em ordem, as transações da cadeia, e todos os nós chegam ao
mesmo valor. Cada usuário tem um saldo livre e um saldo comprometido
(créditos bloqueados em reservas ainda não concluídas).

- **Emissão:** o usuário paga à própria empresa, que emite os créditos com
  uma transação `DEPOSITO` assinada por ela. Uma empresa só emite créditos
  para os seus usuários, e toda emissão fica visível ao consórcio.
- **Transferência:** os créditos saem do saldo livre do passageiro para o
  saldo comprometido na reserva (`BLOQUEIO`) e, depois, vão para os
  motoristas na conclusão da viagem (`LIBERACAO`) ou voltam ao passageiro num
  cancelamento.
- **Gasto duplo:** ao validar um bloco, cada nó aplica as transações em
  ordem. Se duas transações tentam gastar o mesmo saldo, a segunda encontra
  saldo insuficiente e o bloco que a contém é rejeitado por todos os nós. Uma
  mesma transação enviada duas vezes também é recusada, porque o ID dela já
  está na cadeia.

### Por que um histórico adulterado é rejeitado

| O nó adulterado... | Por que os outros rejeitam |
|---|---|
| altera um valor e não refaz nada | o ID da transação não corresponde mais ao conteúdo |
| altera o valor e refaz IDs, hashes e assinaturas com a própria chave | a assinatura da transação não é do autor (o nó não tem a chave do usuário) e ele não pode assinar os blocos das outras empresas |
| apaga uma transação e reassina os blocos | passa a "assinar" blocos seguidos (proibido pela alternância), ou a cadeia fica sem mais peso que a original |

Além disso, cada nó relê e revalida periodicamente os blocos gravados no
próprio disco. Ao encontrar adulteração, descarta o bloco alterado e todos os
seguintes e baixa a cadeia correta dos vizinhos, sem intervenção manual.

### Reserva atômica com pagamento

O *two-phase commit* do Problema 2 continua cuidando dos assentos, e a
blockchain cuida do dinheiro. O passageiro assina um **BLOQUEIO** com os
trechos, os motoristas e os valores; cada empresa dona de um trecho confere
motorista, valor e data antes de segurar o assento; só então o bloqueio é
enviado à rede, e a reserva é confirmada quando ele entra num bloco. Se o
coordenador cair, os participantes descobrem a decisão olhando a própria cópia
da cadeia, sem depender dele.

Cada trecho do bloqueio leva o endereço do motorista e o valor daquele
trecho, conferidos pela empresa dona da carona. Na conclusão da viagem, uma
única transação `LIBERACAO` credita a cada motorista o valor dos seus
trechos, mesmo que sejam de empresas diferentes: todos recebem ou nenhum
recebe.

### Limitações conhecidas

- Com 3 empresas, a cadeia só avança com pelo menos 2 ativas. Com duas fora do
  ar, a rede não registra novas operações (mas não aceita nada inválido).
- As chaves das empresas de demonstração ficam em `rede/chaves/` para
  facilitar a execução; num consórcio real, cada empresa guardaria só a sua.
- A conclusão da viagem é declarada por quem participou dela (passageiro, ou
  motorista depois do dia da viagem); o sistema não comprova fisicamente que a
  viagem aconteceu.
- A rede não verifica se o CPF é verdadeiro: quem confere os documentos é a
  empresa, no cadastro.

</details>

<details>
<summary><b>Regras do consórcio</b></summary>


| Operação | Regra aplicada pela rede |
|---|---|
| Compra de créditos | Só uma empresa do consórcio emite créditos, e só para os seus usuários |
| Reserva | Recusada sem saldo para o itinerário inteiro |
| Conclusão da viagem | Pelo passageiro a qualquer momento, ou por um motorista do itinerário a partir do dia seguinte ao da viagem; paga todos os motoristas de uma vez |
| Cancelamento pelo passageiro | Antes do dia da viagem: devolução de 100%. No dia: 50% de devolução, 50% para os motoristas e registro de cancelamento tardio. Depois do dia: não é permitido |
| Cancelamento da carona pelo motorista | Devolução de 100% a todos os itinerários que usavam a carona; registro na reputação do motorista |
| Avaliação | Só depois da viagem concluída, só entre passageiro e motorista da mesma viagem, uma vez por avaliado |
| Ausência no embarque | Registrada por um motorista do itinerário, a partir do dia da viagem |
| Denúncia | Entre participantes da mesma reserva, com motivo |

O prazo do cancelamento é decidido pela rede, comparando o dia do bloco que
registra o cancelamento (no fuso de Brasília) com a data da viagem. O horário
de cada bloco é conferido por todos os nós, que rejeitam um bloco com horário
anterior ao do bloco anterior ou mais de 10 minutos no futuro. Assim, nenhuma
empresa consegue alterar a data para aplicar a regra que lhe convém.

</details>

<details>
<summary><b>Estrutura do projeto</b></summary>


```
cmd/servidor/            servidor da empresa e nó da blockchain
  ledger.go              nó: fila de transações, produção de blocos, sincronização, verificação do disco
  servidor.go            coordenador e participante da reserva atômica
  handlers.go, api.go    protocolo TCP dos clientes e API REST entre as empresas
cmd/cliente-motorista/   cliente de terminal do motorista
cmd/cliente-passageiro/  cliente de terminal do passageiro
cmd/simulador/           gera carga com muitos passageiros simultâneos
cmd/auditor/             revalida a cadeia e audita saldos, usuários e itinerários
cmd/adulterar/           pede a um nó que adultere o próprio histórico (demonstração)
cmd/gerar-rede/          gera a configuração do consórcio (gênese e chaves das empresas)
internal/blockchain/     transações, blocos, regras de negócio, consenso e criptografia
internal/cliente/        partes comuns dos clientes
internal/protocolo/      mensagens do protocolo TCP
internal/dominio/        carona, reserva e participação
rede/                    genesis.json e chaves das empresas de demonstração
docker/                  Dockerfiles
docs/                    protocolo, API REST e diagrama
```

</details>

<details>
<summary><b>Requisitos</b></summary>


A execução do sistema exige apenas o **Docker** (com o Docker Compose, para a
execução em uma única máquina). Não é necessário instalar o Go: a compilação
ocorre dentro das próprias imagens, e os testes automatizados são executados
na imagem oficial `golang:1.23`.

</details>

<details>
<summary><b>Como executar</b></summary>


### Numa máquina só (Docker Compose)

Sobe as três empresas, já ligadas entre si:

```bash
docker compose up --build -d vaijunto rotasul caminhonorte
docker compose logs -f
```

Clientes (em outros terminais):

```bash
docker compose run --rm cliente-passageiro vaijunto:8080
docker compose run --rm cliente-motorista rotasul:8080
```

Para parar e apagar os dados: `docker compose down -v`.

### Em três máquinas (laboratório)

Em **cada** máquina, com a pasta do projeto copiada (por exemplo, extraída do
ZIP do repositório):

1. Descobrir o IP da máquina com `hostname -I` e conferir a data e a hora com
   `date` (precisam estar corretas, com tolerância de alguns minutos).
2. Remover contêineres e volumes antigos com o mesmo nome, se existirem:

   ```bash
   docker rm -f vaijunto rotasul caminhonorte
   docker volume rm dados-vaijunto dados-rotasul dados-caminhonorte
   ```

3. Construir as imagens (sempre no mesmo dia, para não usar uma imagem antiga).
   A imagem do servidor é a mesma para as três empresas: a empresa de cada
   máquina é definida no passo 4, pela flag `-empresa`.

   Nas três máquinas, o servidor e os clientes:

   ```bash
   docker build -t vaijunto-servidor -f docker/servidor.Dockerfile .
   docker build -t vaijunto-cliente-motorista -f docker/cliente-motorista.Dockerfile .
   docker build -t vaijunto-cliente-passageiro -f docker/cliente-passageiro.Dockerfile .
   ```

   Em apenas uma das máquinas, as ferramentas (auditor e adulteração) e o
   simulador, que acessam os três servidores pelos IPs:

   ```bash
   docker build -t vaijunto-ferramentas -f docker/ferramentas.Dockerfile .
   docker build -t vaijunto-simulador -f docker/simulador.Dockerfile .
   ```

4. Subir **a empresa daquela máquina**, informando os IPs das outras duas. Com
   as máquinas nos IPs `IP1`, `IP2` e `IP3`:

   ```bash
   # Máquina 1
   docker run -d --name vaijunto -p 8080:8080 -p 9090:9090 -v dados-vaijunto:/dados \
     vaijunto-servidor -empresa=vaijunto -vizinhos=http://IP2:9090,http://IP3:9090 -permitir-adulteracao

   # Máquina 2
   docker run -d --name rotasul -p 8080:8080 -p 9090:9090 -v dados-rotasul:/dados \
     vaijunto-servidor -empresa=rotasul -vizinhos=http://IP1:9090,http://IP3:9090 -permitir-adulteracao

   # Máquina 3
   docker run -d --name caminhonorte -p 8080:8080 -p 9090:9090 -v dados-caminhonorte:/dados \
     vaijunto-servidor -empresa=caminhonorte -vizinhos=http://IP1:9090,http://IP2:9090 -permitir-adulteracao
   ```

   O log de cada empresa é acompanhado com `docker logs -f <empresa>`. Uma
   empresa pode ser derrubada com `docker kill <empresa>` e religada com
   `docker start <empresa>`; ao voltar, ela recupera a cadeia dos vizinhos.

5. Abrir os clientes, apontando para o servidor de uma empresa:

   ```bash
   docker run -it --rm -v chaves:/chaves vaijunto-cliente-passageiro IP1:8080
   docker run -it --rm -v chaves:/chaves vaijunto-cliente-motorista IP2:8080
   ```

   O volume `chaves` guarda as chaves privadas dos usuários entre uma
   execução e outra.

Para provocar falhas durante a execução:

- **Interrupção de um nó:** `docker kill <empresa>` derruba a empresa, e
  `docker start <empresa>` a religa.
- **Adulteração do histórico:** a ferramenta `adulterar` (ver "Testes e
  ferramentas") altera o histórico de um nó e mostra a rejeição pelos outros.

Ao terminar, os contêineres e volumes devem ser removidos (passo 2), para
liberar as portas para o próximo grupo.

### Flags do servidor

| Flag | Padrão | Uso |
|---|---|---|
| `-empresa` | (obrigatória) | ID da empresa, que precisa estar no `genesis.json` |
| `-vizinhos` | | URLs HTTP das outras empresas, separadas por vírgula |
| `-porta-tcp` / `-porta-http` | 8080 / 9090 | Portas dos clientes e da API entre empresas |
| `-genesis` | `rede/genesis.json` | Configuração do consórcio |
| `-chave` | `<pasta do genesis>/chaves/<empresa>.pem` | Chave privada da empresa |
| `-intervalo-bloco` | 1s | Espera antes de assinar um bloco, quando é a vez da empresa |
| `-verificacao` | 10s | Intervalo da revalidação dos blocos gravados em disco |
| `-permitir-adulteracao` | desligada | Libera a demonstração de adulteração |
| `-prazo-decisao` | 10s | Tempo que um assento fica segurado antes de o participante consultar a decisão |
| `-dados` | `dados` | Pasta onde a empresa grava o seu estado e os blocos |

### Configuração do consórcio

A pasta `rede/` traz o `genesis.json` (empresas e chaves públicas) e as chaves
privadas das três empresas. Para gerar um consórcio novo, com outras
empresas:

```bash
docker run --rm -v "$PWD:/src" -w /src golang:1.23 go run ./cmd/gerar-rede \
  -empresas vaijunto,rotasul,caminhonorte -saida rede -sobrescrever
```

Um consórcio novo invalida as cadeias gravadas com o anterior.

</details>

<details>
<summary><b>Como usar</b></summary>


No primeiro acesso, o cliente gera o par de chaves do usuário, pede o CPF
(só o hash vai para a blockchain) e registra o usuário. A chave privada fica
em `chaves/<empresa>/<nome>.pem`. Para usar a mesma conta em outro
computador, basta copiar esse arquivo para o mesmo lugar.

| Passageiro | Motorista |
|---|---|
| Listar caronas do consórcio | Publicar carona (rota, data, preço e assentos por trecho) |
| Buscar itinerários (com a reputação de cada motorista) e reservar | Listar caronas |
| Ver reservas e a situação do pagamento | Consultar passageiros e a situação do pagamento de cada um |
| Cancelar reserva | Cancelar carona |
| Concluir viagem (libera o pagamento) | Pedir a liberação do pagamento (depois do dia da viagem) |
| Avaliar e denunciar motorista | Registrar ausência, avaliar e denunciar passageiro |
| Ver saldo e comprar créditos | Ver saldo |
| Consultar a reputação de qualquer usuário | Consultar a reputação de qualquer usuário |

As datas seguem o formato `DD/MM/AAAA`, e os nomes das cidades precisam ser
digitados exatamente iguais nas caronas e nas buscas.

</details>

<details>
<summary><b>Testes e ferramentas</b></summary>


### Testes automatizados

O projeto inclui testes escritos em Go (arquivos `_test.go`), que verificam o
sistema de forma automática, sem a necessidade de subir a rede nem de usar os
clientes. São executados, a partir da pasta do projeto, com o comando:

```bash
docker run --rm -v "$PWD:/src" -w /src golang:1.23 go test -race ./... -v
```

No PowerShell, o volume é informado como `"${PWD}:/src"`. A opção `-race`
ativa o detector de condições de corrida do Go.

Os testes estão organizados em dois grupos:

- **Regras da blockchain** (`internal/blockchain`): assinatura das transações,
  gasto duplo, repetição de transação, regras de cancelamento, cancelamento de
  carona, migração de empresa com o mesmo CPF, validade do pagamento,
  alternância das empresas na assinatura dos blocos e rejeição dos três modos
  de adulteração.
- **Consórcio completo** (`cmd/servidor`): cada empresa é iniciada como um
  processo real do servidor, e os cenários são executados sobre essa rede:
  - 300 passageiros disputando itinerários que cruzam as três empresas, com
    uma empresa derrubada e religada no meio da carga;
  - queda do coordenador no meio de uma reserva;
  - queda de um participante depois de aceitar a reserva;
  - adulteração do histórico de um nó nos três modos.

  Ao final de cada cenário, verifica-se que nenhum assento foi vendido duas
  vezes, nenhum itinerário ficou pela metade, toda reserva confirmada tem o
  pagamento registrado na cadeia, nenhuma reserva abortada deixou créditos
  comprometidos e todos os nós terminam com a mesma cadeia válida.

### Simulador

Gera carga com passageiros simultâneos (cada um com a sua chave, registrado e
com créditos) que buscam, reservam, cancelam, concluem viagens e avaliam
motoristas. Com `-semear`, publica antes caronas encadeadas entre as
empresas.

```bash
docker run --rm vaijunto-simulador -servidores=IP1:8080,IP2:8080,IP3:8080 -semear -passageiros 300 -duracao 30s
```

### Auditor

Baixa a cadeia de cada nó informado, revalida tudo localmente e mostra se
cada nó tem uma cadeia válida.

```bash
docker run --rm vaijunto-ferramentas auditor -nos http://IP1:9090,http://IP2:9090,http://IP3:9090
docker run --rm vaijunto-ferramentas auditor -nos http://IP1:9090 saldo Maria@vaijunto
docker run --rm vaijunto-ferramentas auditor -nos http://IP1:9090 usuario Joao@rotasul
docker run --rm vaijunto-ferramentas auditor -nos http://IP1:9090 itinerario <início do ID do bloqueio>
docker run --rm vaijunto-ferramentas auditor -nos http://IP1:9090 blocos
```

### Adulteração do histórico

Com o servidor iniciado com `-permitir-adulteracao`, pede ao nó que altere o
próprio histórico e mostra a reação dos outros nós. Os modos são `valor`,
`recalcular` e `apagar`; `-bloco N` escolhe o bloco (o padrão é o mais
recente com uma transação adequada).

```bash
docker run --rm vaijunto-ferramentas adulterar -no http://IP2:9090 -modo valor
```


</details>

<details>
<summary><b>Documentação</b></summary>


- [`docs/protocolo.md`](docs/protocolo.md): protocolo TCP entre os clientes e o servidor da empresa.
- [`docs/api-rest.md`](docs/api-rest.md): API REST entre as empresas, consenso, validação, falhas e recuperação.
- [`docs/diagrama3.pdf`](docs/diagrama3.pdf): arquitetura e fluxo da reserva com pagamento.

</details>
