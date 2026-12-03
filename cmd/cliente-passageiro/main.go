// Cliente passageiro: conecta no servidor da sua empresa, faz login (e o registro
// na blockchain no primeiro acesso), busca e reserva itinerários, cancela,
// conclui a viagem, avalia e denuncia motoristas e consulta saldo e reputação.
// As operações de valor e reputação são assinadas aqui, com a chave do usuário.
//
// Uso: cliente-passageiro [-chaves pasta] <host:porta>
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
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
		fmt.Println("Uso: cliente-passageiro [-chaves pasta] <host:porta>")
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

	// Loop principal: login (com registro no primeiro acesso) e menu do passageiro
	for {
		u := cliente.Entra(enviar, ler, *pastaChaves)
		menuPassageiro(u, ler, enviar)
		fmt.Println("\n(Sessao encerrada — para fechar o programa de vez, use Ctrl+C)")
	}
}

// Exibe as opções para o passageiro, e chama a função correspondente à opção escolhida.
func menuPassageiro(u *cliente.Usuario, ler cliente.Le, enviar cliente.Envia) {
	for {
		fmt.Println("\n[1] Listar caronas" +
			"\n[2] Buscar itinerarios e reservar" +
			"\n[3] Minhas reservas" +
			"\n[4] Cancelar reserva" +
			"\n[5] Concluir viagem (libera o pagamento aos motoristas)" +
			"\n[6] Avaliar motorista" +
			"\n[7] Denunciar motorista" +
			"\n[8] Saldo" +
			"\n[9] Comprar creditos" +
			"\n[10] Consultar reputacao de um usuario" +
			"\n[0] Voltar ao menu inicial")
		switch ler("> ") {
		case "1":
			listarCaronas(enviar)
		case "2":
			buscarEReservar(u, ler, enviar)
		case "3":
			listarMinhasReservas(enviar)
		case "4":
			cancelarReserva(u, ler, enviar)
		case "5":
			concluirViagem(u, ler, enviar)
		case "6":
			avaliarMotorista(u, ler, enviar)
		case "7":
			denunciarMotorista(u, ler, enviar)
		case "8":
			cliente.MostraSaldo(enviar)
		case "9":
			cliente.CompraCreditos(enviar, ler)
		case "10":
			cliente.ConsultaReputacao(enviar, ler)
		case "0":
			return
		default:
			fmt.Println("Opcao invalida!\nTente novamente.")
		}
	}
}

// lerLinha lê uma linha do teclado, mostrando o prompt, e devolve a linha sem espaços
func lerLinha(leitor *bufio.Reader, prompt string) string {
	fmt.Print(prompt)
	linha, err := leitor.ReadString('\n')
	if err != nil {
		fmt.Println("\nEntrada encerrada, fechando o cliente.")
		os.Exit(0)
	}
	return strings.TrimSpace(linha)
}

// lerData insiste no mesmo campo até receber uma data real, exatamente no
// formato DD/MM/AAAA (dia/mês/ano válidos de verdade, não só o formato).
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

// Exibe a lista de caronas publicadas no consórcio.
func listarCaronas(enviar cliente.Envia) {
	resp := enviar(protocolo.ListarCaronas, struct{}{})
	if !resp.Ok {
		fmt.Println("Erro:", resp.Erro)
		return
	}
	var dados protocolo.ListarCaronasResp
	if !cliente.Decodifica(resp.Dados, &dados) {
		return
	}
	if len(dados.Caronas) == 0 {
		fmt.Println("Nenhuma carona publicada ainda.")
		return
	}
	for _, c := range dados.Caronas {
		fmt.Printf("\nID: %s\nEmpresa: %s\nMotorista: %s\nRota: %s\nData: %s\nAssentos livres: %v\nPreco por trecho: %v\n",
			c.ID, c.Empresa, c.Motorista, strings.Join(c.Rota, " -> "), c.Data, c.AssentosLivres, c.PrecoPorTrecho)
		for i := 0; i < len(c.Rota)-1; i++ {
			fmt.Printf("Trecho %d: %s -> %s\n", i, c.Rota[i], c.Rota[i+1])
		}
	}
}

// Busca itinerários e reserva um deles, assinando o BLOQUEIO do pagamento
func buscarEReservar(u *cliente.Usuario, ler cliente.Le, enviar cliente.Envia) {
	origem := ler("Origem: ")
	destino := ler("Destino: ")
	data := lerData(ler, "Data (formato DD/MM/AAAA): ")

	resp := enviar(protocolo.BuscarItinerarios, protocolo.BuscarItinerariosReq{Origem: origem, Destino: destino, Data: data})
	if !resp.Ok {
		fmt.Println("Erro:", resp.Erro)
		return
	}
	var dados protocolo.BuscarItinerariosResp
	if !cliente.Decodifica(resp.Dados, &dados) {
		return
	}
	if len(dados.Itinerarios) == 0 {
		fmt.Println("Nenhum itinerario encontrado para essa origem/destino/data.")
		return
	}

	for i, it := range dados.Itinerarios {
		fmt.Printf("[%d] Preco total = %.2f\n", i, it.Preco)
		for _, item := range it.Itens {
			fmt.Printf("    %s -> %s (Empresa %s | Carona %s | Trechos %d-%d | R$ %.2f)\n",
				item.Origem, item.Destino, item.Empresa, item.CaronaID, item.TrechoInicio, item.TrechoFim, item.Preco)
			fmt.Printf("        Motorista %s: %s\n", item.MotoristaNome, cliente.FormataReputacao(item.Reputacao))
		}
	}

	var idx int
	for {
		escolha := ler("Escolha o itinerario pelo numero (Enter para nao reservar): ")
		if escolha == "" {
			return
		}
		valor, err := strconv.Atoi(escolha)
		if err != nil || valor < 0 || valor >= len(dados.Itinerarios) {
			fmt.Println("Numero invalido! Escolha um dos itinerarios listados acima.")
			continue
		}
		idx = valor
		break
	}
	if !u.PodeAssinar() {
		return
	}

	// Monta e assina o bloqueio do pagamento do itinerário inteiro
	// Vale por alguns blocos a partir da altura atual da cadeia
	bloqueio := blockchain.DadosBloqueio{Data: data, ValidoAte: dados.Altura + cliente.JanelaValidade}
	for _, item := range dados.Itinerarios[idx].Itens {
		bloqueio.Itens = append(bloqueio.Itens, blockchain.ItemBloqueio{
			Empresa:      item.Empresa,
			CaronaID:     item.CaronaID,
			TrechoInicio: item.TrechoInicio,
			TrechoFim:    item.TrechoFim,
			Origem:       item.Origem,
			Destino:      item.Destino,
			Motorista:    item.Motorista,
			Valor:        blockchain.Centavos(item.Preco),
		})
	}
	t, err := u.Assina(blockchain.TipoBloqueio, bloqueio)
	if err != nil {
		fmt.Println("Erro ao assinar:", err)
		return
	}
	fmt.Println("Reservando os assentos e registrando o pagamento na blockchain...")
	respReserva := enviar(protocolo.Reservar, protocolo.ReservarReq{Bloqueio: t})
	if !respReserva.Ok {
		fmt.Println("Reserva recusada:", respReserva.Erro)
		return
	}
	var feita protocolo.ReservarResp
	if cliente.Decodifica(respReserva.Dados, &feita) {
		fmt.Printf("Reserva confirmada. ID: %s (pagamento %s comprometido na blockchain)\n", feita.ReservaID, blockchain.Abrevia(feita.Bloqueio))
	}
}

// buscaReservas devolve as reservas confirmadas do passageiro
func buscaReservas(enviar cliente.Envia) []protocolo.ReservaResumo {
	resp := enviar(protocolo.ListarMinhasReservas, struct{}{})
	if !resp.Ok {
		fmt.Println("Erro:", resp.Erro)
		return nil
	}
	var dados protocolo.ListarMinhasReservasResp
	if !cliente.Decodifica(resp.Dados, &dados) {
		return nil
	}
	return dados.Reservas
}

// Lista as reservas com a situação do pagamento na blockchain.
func listarMinhasReservas(enviar cliente.Envia) {
	reservas := buscaReservas(enviar)
	if len(reservas) == 0 {
		fmt.Println("Voce nao tem reservas ativas.")
		return
	}
	for _, r := range reservas {
		fmt.Printf("reserva=%s | pagamento %s: %s creditos, %s\n", r.ID, blockchain.Abrevia(r.Bloqueio), blockchain.FormataCreditos(r.Total), r.Situacao)
		for _, item := range r.Itens {
			fmt.Printf("   %s -> %s (empresa %s, carona %s, trechos %d-%d, R$ %.2f, motorista %s)\n",
				item.Origem, item.Destino, item.Empresa, item.CaronaID, item.TrechoInicio, item.TrechoFim, item.Preco, item.MotoristaNome)
		}
	}
}

// escolheReserva pede o ID de uma das reservas do passageiro
func escolheReserva(ler cliente.Le, enviar cliente.Envia) (protocolo.ReservaResumo, bool) {
	reservas := buscaReservas(enviar)
	if len(reservas) == 0 {
		fmt.Println("Voce nao tem reservas.")
		return protocolo.ReservaResumo{}, false
	}
	for _, r := range reservas {
		fmt.Printf("  %s (pagamento %s)\n", r.ID, r.Situacao)
	}
	id := ler("ID da reserva: ")
	for _, r := range reservas {
		if r.ID == id {
			return r, true
		}
	}
	fmt.Println("Reserva nao encontrada.")
	return protocolo.ReservaResumo{}, false
}

// Cancela uma reserva (a devolução é calculada pela rede)
func cancelarReserva(u *cliente.Usuario, ler cliente.Le, enviar cliente.Envia) {
	r, ok := escolheReserva(ler, enviar)
	if !ok || !u.PodeAssinar() {
		return
	}
	t, err := u.Assina(blockchain.TipoCancelamento, blockchain.DadosReferencia{Bloqueio: r.Bloqueio})
	if err != nil {
		fmt.Println("Erro ao assinar:", err)
		return
	}
	fmt.Println("Registrando o cancelamento na blockchain...")
	resp := enviar(protocolo.CancelarReserva, protocolo.CancelarReservaReq{ReservaID: r.ID, Transacao: t})
	if !resp.Ok {
		fmt.Println("Erro:", resp.Erro)
		return
	}
	fmt.Println("Reserva cancelada. Confira o saldo para ver a devolucao aplicada pela rede.")
}

// Conclui a viagem: libera o pagamento a todos os motoristas do itinerário
func concluirViagem(u *cliente.Usuario, ler cliente.Le, enviar cliente.Envia) {
	r, ok := escolheReserva(ler, enviar)
	if !ok || !u.PodeAssinar() {
		return
	}
	cliente.EnviaAssinada(enviar, u, blockchain.TipoLiberacao, blockchain.DadosReferencia{Bloqueio: r.Bloqueio})
}

// escolheMotorista pede um dos motoristas da reserva
func escolheMotorista(ler cliente.Le, r protocolo.ReservaResumo) (string, bool) {
	var enderecos []string
	vistos := make(map[string]bool)
	for _, item := range r.Itens {
		if !vistos[item.Motorista] {
			vistos[item.Motorista] = true
			enderecos = append(enderecos, item.Motorista)
			fmt.Printf("  [%d] %s (carona %s)\n", len(enderecos)-1, item.MotoristaNome, item.CaronaID)
		}
	}
	if len(enderecos) == 0 {
		return "", false
	}
	return enderecos[cliente.LeInteiro(ler, "Motorista: ", 0, len(enderecos)-1)], true
}

// Avalia um motorista de uma viagem concluída (nota de 1 a 5)
func avaliarMotorista(u *cliente.Usuario, ler cliente.Le, enviar cliente.Envia) {
	r, ok := escolheReserva(ler, enviar)
	if !ok || !u.PodeAssinar() {
		return
	}
	motorista, ok := escolheMotorista(ler, r)
	if !ok {
		return
	}
	nota := cliente.LeInteiro(ler, "Nota (1 a 5): ", 1, 5)
	comentario := ler("Comentario (opcional): ")
	cliente.EnviaAssinada(enviar, u, blockchain.TipoAvaliacao, blockchain.DadosAvaliacao{
		Bloqueio: r.Bloqueio, Avaliado: motorista, Nota: nota, Comentario: comentario,
	})
}

// Denuncia um motorista de uma reserva
func denunciarMotorista(u *cliente.Usuario, ler cliente.Le, enviar cliente.Envia) {
	r, ok := escolheReserva(ler, enviar)
	if !ok || !u.PodeAssinar() {
		return
	}
	motorista, ok := escolheMotorista(ler, r)
	if !ok {
		return
	}
	motivo := ler("Motivo: ")
	cliente.EnviaAssinada(enviar, u, blockchain.TipoDenuncia, blockchain.DadosDenuncia{
		Bloqueio: r.Bloqueio, Denunciado: motorista, Motivo: motivo,
	})
}
