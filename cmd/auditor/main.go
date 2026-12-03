// Auditor: baixa a cadeia de um ou mais nós e revalida tudo localmente, confiando
// só no genesis.json. Mostra quais nós têm cadeia válida e permite consultar o
// histórico de um saldo, de um usuário ou de um itinerário.
//
// Uso: auditor [-genesis rede/genesis.json] -nos http://ip:9090[,http://ip2:9090] [comando] [argumento]
//
//	verificar              (padrão) revalida a cadeia de cada nó e compara os nós
//	blocos                 lista os blocos, quem assinou e as transações
//	saldo <usuario>        extrato dos créditos (usuario = nome@empresa ou endereço)
//	usuario <usuario>      registro, contas da mesma pessoa e reputação
//	itinerario <bloqueio>  histórico do pagamento de um itinerário (aceita o início do ID)
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"vaijunto/internal/blockchain"
)

var clienteHTTP = &http.Client{Timeout: 15 * time.Second}

// cadeiaDoNo é o resultado da auditoria de um nó
type cadeiaDoNo struct {
	endereco string
	blocos   []blockchain.Bloco
	res      blockchain.ResultadoValidacao
	erro     error // Erro de rede
}

func main() {
	genesis := flag.String("genesis", "rede/genesis.json", "arquivo de configuracao do consorcio")
	nos := flag.String("nos", "http://127.0.0.1:9090", "enderecos HTTP dos nos a auditar, separados por virgula")
	flag.Parse()

	g, err := blockchain.CarregaGenesis(*genesis)
	if err != nil {
		fmt.Println("Erro ao ler o genesis:", err)
		os.Exit(1)
	}

	comando := "verificar"
	if flag.NArg() > 0 {
		comando = flag.Arg(0)
	}
	argumento := ""
	if flag.NArg() > 1 {
		argumento = strings.Join(flag.Args()[1:], " ")
	}

	// Baixa e revalida a cadeia de cada nó
	var auditados []cadeiaDoNo
	for _, endereco := range strings.Split(*nos, ",") {
		endereco = strings.TrimSuffix(strings.TrimSpace(endereco), "/")
		if endereco != "" {
			auditados = append(auditados, audita(g, endereco))
		}
	}
	referencia := mostraVerificacao(auditados)
	if referencia == nil {
		fmt.Println("\nNenhum no forneceu uma cadeia valida.")
		os.Exit(1)
	}

	switch comando {
	case "verificar":
	case "blocos":
		listaBlocos(g, referencia)
	case "saldo":
		extrato(g, referencia, argumento)
	case "usuario":
		mostraUsuario(referencia, argumento)
	case "itinerario":
		mostraItinerario(referencia, argumento)
	default:
		fmt.Println("Comando desconhecido:", comando)
		os.Exit(1)
	}
}

// audita baixa a cadeia do nó e a revalida desde o gênese
func audita(g *blockchain.Genesis, endereco string) cadeiaDoNo {
	c := cadeiaDoNo{endereco: endereco}
	resp, err := clienteHTTP.Get(endereco + "/ledger/cadeia")
	if err != nil {
		c.erro = err
		return c
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(&c.blocos); err != nil {
		c.erro = fmt.Errorf("resposta invalida: %v", err)
		return c
	}
	c.res = g.ValidaCadeia(c.blocos, time.Now().UnixMilli())
	return c
}

// mostraVerificacao imprime o resultado de cada nó e devolve a cadeia válida
// de maior peso (a referência para as consultas)
func mostraVerificacao(auditados []cadeiaDoNo) *cadeiaDoNo {
	fmt.Println("=== Verificacao das cadeias ===")
	var referencia *cadeiaDoNo
	for i := range auditados {
		c := &auditados[i]
		switch {
		case c.erro != nil:
			fmt.Printf("%s: inacessivel (%v)\n", c.endereco, c.erro)
		case c.res.Erro != nil:
			fmt.Printf("%s: CADEIA INVALIDA - %v\n", c.endereco, c.res.Erro)
			fmt.Printf("   (so os blocos 0 a %d sao validos; o restante foi adulterado ou nao confere)\n", c.res.Validos-1)
		default:
			topo := c.blocos[len(c.blocos)-1]
			fmt.Printf("%s: cadeia VALIDA - %d bloco(s), peso %d, topo %s\n", c.endereco, len(c.blocos)-1, c.res.Peso, blockchain.Abrevia(topo.Hash))
			if referencia == nil || c.res.Peso > referencia.res.Peso {
				referencia = c
			}
		}
	}
	if referencia == nil {
		return nil
	}
	// Compara os nós válidos com a referência
	for i := range auditados {
		c := &auditados[i]
		if c == referencia || c.erro != nil || c.res.Erro != nil {
			continue
		}
		n := len(c.blocos)
		if n <= len(referencia.blocos) && referencia.blocos[n-1].Hash == c.blocos[n-1].Hash {
			if n < len(referencia.blocos) {
				fmt.Printf("%s esta %d bloco(s) atras de %s (mesmo historico)\n", c.endereco, len(referencia.blocos)-n, referencia.endereco)
			}
		} else {
			fmt.Printf("%s DIVERGE de %s (bifurcacao: vale a de maior peso)\n", c.endereco, referencia.endereco)
		}
	}
	fmt.Printf("Consultas feitas sobre a cadeia de %s, revalidada localmente.\n", referencia.endereco)
	return referencia
}

// listaBlocos mostra cada bloco, quem assinou e as transações
func listaBlocos(g *blockchain.Genesis, c *cadeiaDoNo) {
	fmt.Println("\n=== Blocos ===")
	for _, b := range c.blocos[1:] {
		vez := "na vez"
		if g.DaVez(b.Indice) != b.Validador {
			vez = "fora da vez"
		}
		fmt.Printf("#%d %s assinado por %s (%s) hash %s anterior %s\n", b.Indice, blockchain.FormataHorario(b.Timestamp),
			b.Validador, vez, blockchain.Abrevia(b.Hash), blockchain.Abrevia(b.HashAnterior))
		for _, t := range b.Transacoes {
			fmt.Printf("     %s %s por %s\n", blockchain.Abrevia(t.ID), t.Tipo, c.res.Estado.NomeDe(t.Autor()))
		}
	}
}

// resolve converte "nome@empresa" ou endereço num endereço registrado
func resolve(e *blockchain.Estado, usuario string) (string, bool) {
	if nome, empresa, ok := strings.Cut(usuario, "@"); ok {
		return e.EnderecoDe(empresa, nome)
	}
	_, ok := e.Usuarios[usuario]
	return usuario, ok
}

// Reaplica a cadeia transação a transação e mostra cada mudança no saldo
func extrato(g *blockchain.Genesis, c *cadeiaDoNo, usuario string) {
	endereco, ok := resolve(c.res.Estado, usuario)
	if !ok {
		fmt.Println("Usuario nao encontrado:", usuario)
		return
	}
	fmt.Printf("\n=== Extrato de %s (%s) ===\n", c.res.Estado.NomeDe(endereco), endereco)
	estado := g.EstadoInicial()
	for _, b := range c.blocos[1:] {
		for _, t := range b.Transacoes {
			livreAntes, bloqAntes := estado.Saldos[endereco], estado.Bloqueado(endereco)
			estado.Aplica(t, b.Timestamp, b.Indice)
			livre, bloq := estado.Saldos[endereco], estado.Bloqueado(endereco)
			if livre == livreAntes && bloq == bloqAntes {
				continue
			}
			fmt.Printf("bloco #%-4d %s %-20s por %-22s livre %+9s -> %9s | comprometido %9s\n",
				b.Indice, blockchain.FormataHorario(b.Timestamp), t.Tipo, estado.NomeDe(t.Autor()),
				blockchain.FormataCreditos(livre-livreAntes), blockchain.FormataCreditos(livre), blockchain.FormataCreditos(bloq))
		}
	}
	fmt.Printf("Saldo final: livre %s, comprometido %s\n",
		blockchain.FormataCreditos(estado.Saldos[endereco]), blockchain.FormataCreditos(estado.Bloqueado(endereco)))
}

// mostraUsuario mostra o registro, as contas da mesma pessoa e a reputação
func mostraUsuario(c *cadeiaDoNo, usuario string) {
	e := c.res.Estado
	endereco, ok := resolve(e, usuario)
	if !ok {
		fmt.Println("Usuario nao encontrado:", usuario)
		return
	}
	u := e.Usuarios[endereco]
	pessoa, resumo, _ := e.Reputacao(endereco)
	fmt.Printf("\n=== Usuario %s@%s ===\nEndereco: %s\nRegistrado no bloco #%d\n", u.Nome, u.Empresa, endereco, u.Bloco)
	fmt.Println("Contas da mesma pessoa (mesmo CPF):")
	for _, outro := range pessoa.Enderecos {
		fmt.Printf("   %s (%s)\n", e.NomeDe(outro), outro)
	}
	fmt.Printf("Reputacao: %d avaliacao(oes), media %.1f, %d ausencia(s), %d cancelamento(s) tardio(s), %d carona(s) cancelada(s), %d denuncia(s)\n",
		resumo.Avaliacoes, resumo.Media, resumo.Ausencias, resumo.CancelamentosTardios, resumo.CaronasCanceladas, resumo.Denuncias)
	for _, o := range pessoa.Ocorrencias {
		nota := ""
		if o.Nota > 0 {
			nota = fmt.Sprintf(" nota %d", o.Nota)
		}
		fmt.Printf("   bloco #%d %s %s%s por %s %s (transacao %s)\n", o.Bloco, blockchain.FormataHorario(o.Timestamp),
			o.Tipo, nota, e.NomeDe(o.Autor), o.Detalhe, blockchain.Abrevia(o.Transacao))
	}
	fmt.Println("Pagamentos em que participa:")
	for _, b := range e.BloqueiosDe(endereco) {
		papel := "motorista"
		if b.Passageiro == endereco {
			papel = "passageiro"
		}
		fmt.Printf("   %s (%s) viagem %s, %s creditos, %s\n", blockchain.Abrevia(b.ID), papel, b.Dados.Data, blockchain.FormataCreditos(b.Total), b.Situacao)
	}
}

// mostraItinerario mostra o pagamento de um itinerário e tudo o que o referencia
func mostraItinerario(c *cadeiaDoNo, prefixo string) {
	e := c.res.Estado
	var b *blockchain.Bloqueio
	for id, candidato := range e.Bloqueios {
		if prefixo != "" && strings.HasPrefix(id, prefixo) {
			b = candidato
		}
	}
	if b == nil {
		fmt.Println("Itinerario (bloqueio) nao encontrado:", prefixo)
		return
	}
	fmt.Printf("\n=== Itinerario %s ===\nPassageiro: %s\nViagem em %s, total %s creditos\nComprometido no bloco #%d; situacao: %s\n",
		b.ID, e.NomeDe(b.Passageiro), b.Dados.Data, blockchain.FormataCreditos(b.Total), b.Bloco, b.Situacao)
	for _, item := range b.Dados.Itens {
		fmt.Printf("   %s -> %s carona %s (%s) motorista %s: %s creditos\n", item.Origem, item.Destino,
			item.CaronaID, item.Empresa, e.NomeDe(item.Motorista), blockchain.FormataCreditos(item.Valor))
	}
	fmt.Println("Transacoes que tratam deste itinerario:")
	for _, bloco := range c.blocos[1:] {
		for _, t := range bloco.Transacoes {
			if t.ID == b.ID || strings.Contains(string(t.Dados), b.ID) || t.ID == b.Encerramento {
				fmt.Printf("   bloco #%d %s %s por %s %s\n", bloco.Indice, blockchain.FormataHorario(bloco.Timestamp),
					t.Tipo, e.NomeDe(t.Autor()), string(t.Dados))
			}
		}
	}
}
