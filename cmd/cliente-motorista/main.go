// Cliente motorista: conecta no servidor da sua empresa, faz login (e o registro
// na blockchain no primeiro acesso), publica, lista e cancela caronas, consulta
// passageiros, pede a liberação do pagamento, registra ausência, avalia e
// denuncia passageiros. As operações de valor e reputação são assinadas aqui.
//
// Uso: cliente-motorista [-chaves pasta] <host:porta>
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"vaijunto/internal/blockchain"
	"vaijunto/internal/cliente"
	"vaijunto/internal/protocolo"
)

func main() {
	pastaChaves := flag.String("chaves", cliente.PastaChavesPadrao(), "pasta onde ficam as chaves privadas dos usuarios")
	flag.Parse()
	if flag.NArg() < 1 {
		fmt.Println("Uso: cliente-motorista [-chaves pasta] <host:porta>")
		return
	}

	conn, err := net.Dial("tcp", flag.Arg(0)) // Única chamada que já disca e conecta
	if err != nil {
		fmt.Println("Erro ao conectar:", err)
		return
	}
	defer conn.Close()

	leitorServidor := bufio.NewReader(conn)    // Lê da rede
	leitorTeclado := bufio.NewReader(os.Stdin) // Lê do teclado

	// Envia um pedido ao servidor e espera a resposta.
	enviar := func(tipo string, dados interface{}) protocolo.Resposta {
		corpo, err := json.Marshal(dados)
		if err != nil {
			fmt.Println("Erro interno ao montar o pedido:", err)
			os.Exit(1)
		}
		linha, err := json.Marshal(protocolo.Pedido{Tipo: tipo, Dados: corpo})
		if err != nil {
			fmt.Println("Erro interno ao montar o pedido:", err)
			os.Exit(1)
		}
		if _, err := conn.Write(append(linha, '\n')); err != nil {
			fmt.Println("Conexao com o servidor caiu ao enviar:", err)
			os.Exit(1)
		}
		respLinha, err := leitorServidor.ReadString('\n')
		if err != nil {
			fmt.Println("Conexao com o servidor caiu:", err)
			os.Exit(1)
		}
		var resp protocolo.Resposta
		if err := json.Unmarshal([]byte(respLinha), &resp); err != nil {
			fmt.Println("Resposta invalida do servidor:", err)
			os.Exit(1)
		}
		return resp
	}
	ler := func(prompt string) string { return lerLinha(leitorTeclado, prompt) }

	// Loop principal: login (com registro no primeiro acesso) e menu do motorista
	for {
		u := cliente.Entra(enviar, ler, *pastaChaves)
		menuMotorista(u, ler, enviar)
		fmt.Println("\n(Sessao encerrada — para fechar o programa de vez, use Ctrl+C)")
	}
}

// Exibe as opções para o motorista, e chama a função correspondente à opção escolhida.
func menuMotorista(u *cliente.Usuario, ler cliente.Le, enviar cliente.Envia) {
	for {
		fmt.Println("\n[1] Publicar carona" +
			"\n[2] Listar caronas" +
			"\n[3] Consultar passageiros" +
			"\n[4] Cancelar carona" +
			"\n[5] Pedir liberacao do pagamento (depois do dia da viagem)" +
			"\n[6] Registrar ausencia de passageiro" +
			"\n[7] Avaliar passageiro" +
			"\n[8] Denunciar passageiro" +
			"\n[9] Saldo" +
			"\n[10] Consultar reputacao de um usuario" +
			"\n[0] Voltar ao menu inicial")
		switch ler("> ") {
		case "1":
			publicarCarona(ler, enviar)
		case "2":
			listarCaronas(enviar)
		case "3":
			consultarPassageiros(ler, enviar)
		case "4":
			cancelarCarona(u, ler, enviar)
		case "5":
			acaoSobrePassageiro(u, ler, enviar, blockchain.TipoLiberacao)
		case "6":
			acaoSobrePassageiro(u, ler, enviar, blockchain.TipoAusencia)
		case "7":
			acaoSobrePassageiro(u, ler, enviar, blockchain.TipoAvaliacao)
		case "8":
			acaoSobrePassageiro(u, ler, enviar, blockchain.TipoDenuncia)
		case "9":
			cliente.MostraSaldo(enviar)
		case "10":
			cliente.ConsultaReputacao(enviar, ler)
		case "0":
			return
		default:
			fmt.Println("Opcao invalida!\nTente novamente.")
		}
	}
}

// lerLinha lê uma linha do teclado, mostrando o prompt. Se o usuário encerrar a entrada (Ctrl+C), o programa termina.
func lerLinha(leitor *bufio.Reader, prompt string) string {
	fmt.Print(prompt)
	linha, err := leitor.ReadString('\n')
	if err != nil {
		fmt.Println("\nEntrada encerrada, fechando o cliente.")
		os.Exit(0)
	}
	return strings.TrimSpace(linha)
}

// lerData insiste no mesmo campo até receber uma data real, no formato DD/MM/AAAA
func lerData(ler cliente.Le, prompt string) string {
	for {
		data := ler(prompt)
		if _, err := time.Parse("02/01/2006", data); err != nil {
			fmt.Println("Data invalida! Use exatamente o formato DD/MM/AAAA (ex.: 20/09/2026).")
			continue
		}
		return data
	}
}

// lerValor insiste no mesmo campo até receber um número positivo (inteiro ou com casas decimais)
func lerValor(ler cliente.Le, prompt string) float64 {
	for {
		valor, err := strconv.ParseFloat(strings.ReplaceAll(ler(prompt), ",", "."), 64)
		if err != nil || math.IsNaN(valor) || math.IsInf(valor, 0) || valor <= 0 {
			fmt.Println("Valor invalido! Digite um numero positivo (ex.: 12 ou 12.60).")
			continue
		}
		return valor
	}
}

// Permite ao motorista publicar uma nova carona.
func publicarCarona(ler cliente.Le, enviar cliente.Envia) {
	rotaTexto := ler("Rota:\nOBS.: Escreva as cidades separadas por virgula, " +
		"em ordem. Ex: Salvador, Vitoria da Conquista): ")
	partes := strings.Split(rotaTexto, ",") // Separa a rota em partes por virgula
	rota := make([]string, 0, len(partes))
	for _, p := range partes {
		p = strings.TrimSpace(p)
		if p != "" {
			rota = append(rota, p)
		}
	}
	if len(rota) < 2 { // Pelo menos duas cidades são necessárias para formar uma rota
		fmt.Println("A rota precisa de pelo menos duas cidades")
		return
	}
	numTrechos := len(rota) - 1

	data := lerData(ler, "Data (formato DD/MM/AAAA): ")

	precos := make([]float64, numTrechos)
	assentos := make([]int, numTrechos)
	for i := 0; i < numTrechos; i++ {
		fmt.Printf("\nTrecho %d: %s -> %s\n", i, rota[i], rota[i+1])
		precos[i] = lerValor(ler, "Valor: ")
		assentos[i] = cliente.LeInteiro(ler, "Quantidade de assentos: ", 1, 100)
	}

	resp := enviar(protocolo.PublicarCarona, protocolo.PublicarCaronaReq{
		Rota: rota, Data: data, PrecoPorTrecho: precos, AssentosPorTrecho: assentos,
	})
	if !resp.Ok {
		fmt.Println("Erro:", resp.Erro)
		return
	}
	var dados protocolo.PublicarCaronaResp
	if !cliente.Decodifica(resp.Dados, &dados) {
		return
	}
	fmt.Println("Carona publicada. ID:", dados.CaronaID)
}

// buscaCaronas devolve as caronas ativas do consórcio
func buscaCaronas(enviar cliente.Envia) []protocolo.CaronaResumo {
	resp := enviar(protocolo.ListarCaronas, struct{}{})
	if !resp.Ok {
		fmt.Println("Erro:", resp.Erro)
		return nil
	}
	var dados protocolo.ListarCaronasResp
	if !cliente.Decodifica(resp.Dados, &dados) {
		return nil
	}
	return dados.Caronas
}

// Exibe a lista de caronas publicadas no consórcio.
func listarCaronas(enviar cliente.Envia) {
	caronas := buscaCaronas(enviar)
	if len(caronas) == 0 {
		fmt.Println("Nenhuma carona publicada ainda.")
		return
	}
	for _, c := range caronas {
		fmt.Printf("\nID: %s\nEmpresa: %s\nMotorista: %s\nRota: %s\nData: %s\nAssentos livres: %v\nPreco por trecho: %v\n",
			c.ID, c.Empresa, c.Motorista, strings.Join(c.Rota, " -> "), c.Data, c.AssentosLivres, c.PrecoPorTrecho)
	}
}

// buscaPassageiros devolve os passageiros confirmados de uma carona do motorista
func buscaPassageiros(caronaID string, enviar cliente.Envia) ([]protocolo.PassageiroTrecho, bool) {
	resp := enviar(protocolo.ConsultarPassageiros, protocolo.ConsultarPassageirosReq{CaronaID: caronaID})
	if !resp.Ok {
		fmt.Println("Erro:", resp.Erro)
		return nil, false
	}
	var dados protocolo.ConsultarPassageirosResp
	if !cliente.Decodifica(resp.Dados, &dados) {
		return nil, false
	}
	return dados.Passageiros, true
}

// Mostra os passageiros de uma carona e a situação do pagamento de cada um
func consultarPassageiros(ler cliente.Le, enviar cliente.Envia) {
	passageiros, ok := buscaPassageiros(ler("ID da carona: "), enviar)
	if !ok {
		return
	}
	if len(passageiros) == 0 {
		fmt.Println("Nenhum passageiro nesta carona ainda.")
		return
	}
	for i, p := range passageiros {
		fmt.Printf("[%d] Passageiro %s do trecho %d ao %d | pagamento %s: %s\n",
			i, p.Passageiro, p.TrechoInicio, p.TrechoFim, blockchain.Abrevia(p.Bloqueio), p.Situacao)
	}
}

// Cancela uma carona (os passageiros recebem os créditos de volta)
func cancelarCarona(u *cliente.Usuario, ler cliente.Le, enviar cliente.Envia) {
	id := ler("ID da carona: ")
	if !u.PodeAssinar() {
		return
	}
	var data string
	for _, c := range buscaCaronas(enviar) {
		if c.ID == id {
			data = c.Data
		}
	}
	if data == "" {
		fmt.Println("Carona nao encontrada.")
		return
	}
	t, err := u.Assina(blockchain.TipoCancelamentoCarona, blockchain.DadosCancelamentoCarona{CaronaID: id, Data: data})
	if err != nil {
		fmt.Println("Erro ao assinar:", err)
		return
	}
	fmt.Println("Registrando o cancelamento na blockchain...")
	resp := enviar(protocolo.CancelarCarona, protocolo.CancelarCaronaReq{CaronaID: id, Transacao: t})
	if !resp.Ok {
		fmt.Println("Erro:", resp.Erro)
		return
	}
	fmt.Println("Carona cancelada. Os passageiros receberam os creditos de volta.")
}

// Escolhe um passageiro da carona e assina a operação pedida
func acaoSobrePassageiro(u *cliente.Usuario, ler cliente.Le, enviar cliente.Envia, tipo string) {
	if !u.PodeAssinar() {
		return
	}
	passageiros, ok := buscaPassageiros(ler("ID da carona: "), enviar)
	if !ok {
		return
	}
	if len(passageiros) == 0 {
		fmt.Println("Nenhum passageiro nesta carona.")
		return
	}
	for i, p := range passageiros {
		fmt.Printf("  [%d] %s (pagamento %s)\n", i, p.Passageiro, p.Situacao)
	}
	p := passageiros[cliente.LeInteiro(ler, "Passageiro: ", 0, len(passageiros)-1)]

	switch tipo {
	case blockchain.TipoLiberacao, blockchain.TipoAusencia:
		cliente.EnviaAssinada(enviar, u, tipo, blockchain.DadosReferencia{Bloqueio: p.Bloqueio})
	case blockchain.TipoAvaliacao:
		nota := cliente.LeInteiro(ler, "Nota (1 a 5): ", 1, 5)
		comentario := ler("Comentario (opcional): ")
		cliente.EnviaAssinada(enviar, u, tipo, blockchain.DadosAvaliacao{
			Bloqueio: p.Bloqueio, Avaliado: p.Endereco, Nota: nota, Comentario: comentario,
		})
	case blockchain.TipoDenuncia:
		motivo := ler("Motivo: ")
		cliente.EnviaAssinada(enviar, u, tipo, blockchain.DadosDenuncia{
			Bloqueio: p.Bloqueio, Denunciado: p.Endereco, Motivo: motivo,
		})
	}
}
