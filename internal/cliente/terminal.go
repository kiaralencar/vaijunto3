// Parte dos clientes de terminal ligada à blockchain: login com registro, chave
// privada no computador do usuário (<pasta>/<empresa>/<nome>.pem), assinatura e
// consultas de saldo e reputação.
package cliente

import (
	"crypto/ecdsa"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"vaijunto/internal/blockchain"
	"vaijunto/internal/protocolo"
)

// Envia manda um pedido ao servidor e devolve a resposta
type Envia func(tipo string, dados interface{}) protocolo.Resposta

// Le mostra o prompt e lê uma linha do teclado
type Le func(prompt string) string

// Usuario é quem está logado no cliente
type Usuario struct {
	Nome     string
	Empresa  string
	Endereco string            // Endereço na blockchain
	Chave    *ecdsa.PrivateKey // nil se o arquivo da chave não está neste computador
}

// PodeAssinar indica se o usuário consegue fazer operações de valor e reputação
func (u *Usuario) PodeAssinar() bool {
	if u.Chave == nil || u.Endereco == "" {
		fmt.Println("Operacao indisponivel: a chave privada deste usuario nao esta neste computador.")
		return false
	}
	return true
}

// Assina monta uma transação assinada com a chave privada do usuário
func (u *Usuario) Assina(tipo string, dados interface{}) (blockchain.Transacao, error) {
	return blockchain.NovaTransacao(u.Chave, tipo, dados)
}

// Decodifica os dados de uma resposta, avisando se vierem num formato inesperado
func Decodifica(dados []byte, v interface{}) bool {
	if err := json.Unmarshal(dados, v); err != nil {
		fmt.Println("Resposta invalida do servidor:", err)
		return false
	}
	return true
}

// Faz o login. No primeiro acesso gera as chaves, pede o CPF e registra o usuário
func Entra(enviar Envia, ler Le, pastaChaves string) *Usuario {
	for {
		nome := ler("\nNome: ")
		senha := ler("Senha: ")
		resp := enviar(protocolo.Login, protocolo.LoginReq{Nome: nome, Senha: senha})
		if !resp.Ok {
			fmt.Println("Erro no login:", resp.Erro)
			continue
		}
		var login protocolo.LoginResp
		if !Decodifica(resp.Dados, &login) {
			continue
		}
		u := &Usuario{Nome: nome, Empresa: login.Empresa, Endereco: login.Endereco}
		caminho := blockchain.CaminhoChaveUsuario(pastaChaves, login.Empresa, nome)

		if login.Registrado {
			chave, err := blockchain.CarregaChave(caminho)
			switch {
			case err != nil:
				fmt.Printf("Aviso: a chave privada de %s nao foi encontrada em %s.\n", nome, caminho)
				fmt.Println("Copie o arquivo da chave para esse lugar para reservar, pagar e avaliar. As consultas continuam disponiveis.")
			case blockchain.Endereco(blockchain.ChavePublicaHex(&chave.PublicKey)) != login.Endereco:
				fmt.Printf("Aviso: a chave em %s nao pertence a este usuario. Operacoes assinadas indisponiveis.\n", caminho)
			default:
				u.Chave = chave
			}
			fmt.Printf("Login efetuado como %s@%s (endereco %s)\n", nome, login.Empresa, blockchain.Abrevia(u.Endereco))
			return u
		}

		if err := registra(enviar, ler, u, caminho); err != nil {
			fmt.Println("Registro na blockchain nao concluido:", err)
			continue
		}
		return u
	}
}

// registra cria (ou reaproveita) a chave do usuário e envia a transação REGISTRO
func registra(enviar Envia, ler Le, u *Usuario, caminho string) error {
	fmt.Println("Primeiro acesso: o usuario sera registrado na blockchain do consorcio.")
	chave, err := blockchain.CarregaChave(caminho)
	if err != nil {
		if chave, err = blockchain.GeraChave(); err != nil {
			return err
		}
		if err := blockchain.SalvaChave(caminho, chave); err != nil {
			return fmt.Errorf("nao foi possivel gravar a chave em %s: %v", caminho, err)
		}
		fmt.Println("Par de chaves gerado. Chave privada gravada em", caminho)
	}
	var cpf string
	for {
		cpf = ler("CPF (so o hash vai para a blockchain): ")
		if blockchain.DocumentoValido(cpf) {
			break
		}
		fmt.Println("CPF invalido: digite os 11 digitos.")
	}
	u.Chave = chave
	t, err := u.Assina(blockchain.TipoRegistro, blockchain.DadosRegistro{
		Nome: u.Nome, Empresa: u.Empresa, Documento: blockchain.HashDocumento(cpf),
	})
	if err != nil {
		return err
	}
	fmt.Println("Aguardando o registro entrar num bloco...")
	resp := enviar(protocolo.Registrar, protocolo.TransacaoReq{Transacao: t})
	if !resp.Ok {
		return fmt.Errorf("%s", resp.Erro)
	}
	var r protocolo.TransacaoResp
	if !Decodifica(resp.Dados, &r) {
		return fmt.Errorf("resposta invalida")
	}
	u.Endereco = r.Endereco
	fmt.Printf("Registrado no bloco #%d. Endereco: %s\n", r.Bloco, u.Endereco)
	fmt.Println("Guarde o arquivo", caminho, "- sem ele nao e possivel assinar operacoes noutro computador.")
	return nil
}

// EnviaAssinada assina a transação e a envia ao servidor (ENVIAR_TRANSACAO)
func EnviaAssinada(enviar Envia, u *Usuario, tipo string, dados interface{}) {
	t, err := u.Assina(tipo, dados)
	if err != nil {
		fmt.Println("Erro ao assinar:", err)
		return
	}
	fmt.Println("Aguardando a transacao entrar num bloco...")
	resp := enviar(protocolo.EnviarTransacao, protocolo.TransacaoReq{Transacao: t})
	if !resp.Ok {
		fmt.Println("Recusado:", resp.Erro)
		return
	}
	var r protocolo.TransacaoResp
	if Decodifica(resp.Dados, &r) {
		fmt.Printf("Registrado na blockchain no bloco #%d (transacao %s).\n", r.Bloco, blockchain.Abrevia(t.ID))
	}
}

// MostraSaldo exibe os créditos livres e os comprometidos em reservas
func MostraSaldo(enviar Envia) {
	resp := enviar(protocolo.ConsultarSaldo, struct{}{})
	if !resp.Ok {
		fmt.Println("Erro:", resp.Erro)
		return
	}
	var s protocolo.SaldoResp
	if Decodifica(resp.Dados, &s) {
		fmt.Printf("Endereco: %s\nSaldo livre: %s creditos\nComprometido em reservas: %s creditos\n",
			s.Endereco, blockchain.FormataCreditos(s.Livre), blockchain.FormataCreditos(s.Bloqueado))
	}
}

// CompraCreditos pede à empresa que emita créditos (pagamento feito à empresa)
func CompraCreditos(enviar Envia, ler Le) {
	valor, err := strconv.ParseFloat(strings.ReplaceAll(ler("Valor em reais: "), ",", "."), 64)
	if err != nil || valor <= 0 {
		fmt.Println("Valor invalido.")
		return
	}
	fmt.Println("Aguardando a emissao entrar num bloco...")
	resp := enviar(protocolo.ComprarCreditos, protocolo.ComprarCreditosReq{Valor: valor})
	if !resp.Ok {
		fmt.Println("Erro:", resp.Erro)
		return
	}
	var r protocolo.TransacaoResp
	if Decodifica(resp.Dados, &r) {
		fmt.Printf("Creditos emitidos pela empresa no bloco #%d.\n", r.Bloco)
	}
}

// ConsultaReputacao mostra o histórico público de qualquer usuário
func ConsultaReputacao(enviar Envia, ler Le) {
	usuario := ler("Usuario (nome@empresa ou endereco): ")
	resp := enviar(protocolo.ConsultarReputacao, protocolo.ConsultarReputacaoReq{Usuario: usuario})
	if !resp.Ok {
		fmt.Println("Erro:", resp.Erro)
		return
	}
	var r protocolo.ReputacaoResp
	if !Decodifica(resp.Dados, &r) {
		return
	}
	fmt.Printf("\n%s (endereco %s)\n%s\n", r.Usuario, r.Endereco, FormataReputacao(&r.Resumo))
	if len(r.Ocorrencias) == 0 {
		fmt.Println("Nenhuma ocorrencia registrada.")
	}
	for _, o := range r.Ocorrencias {
		nota := ""
		if o.Nota > 0 {
			nota = fmt.Sprintf(" nota %d", o.Nota)
		}
		fmt.Printf("  [bloco #%d, %s] %s%s por %s %s\n", o.Bloco, o.Horario, o.Tipo, nota, o.Autor, o.Detalhe)
	}
}

// FormataReputacao resume a reputação numa linha
func FormataReputacao(r *blockchain.ResumoReputacao) string {
	if r == nil {
		return "sem historico"
	}
	media := "sem avaliacoes"
	if r.Avaliacoes > 0 {
		media = fmt.Sprintf("nota %.1f (%d avaliacao(oes))", r.Media, r.Avaliacoes)
	}
	texto := fmt.Sprintf("%s | ausencias: %d | cancelamentos tardios: %d | caronas canceladas: %d | denuncias: %d",
		media, r.Ausencias, r.CancelamentosTardios, r.CaronasCanceladas, r.Denuncias)
	if r.Contas > 1 {
		texto += fmt.Sprintf(" | %d contas da mesma pessoa", r.Contas)
	}
	return texto
}

// LeInteiro insiste até receber um inteiro dentro do intervalo
func LeInteiro(ler Le, prompt string, minimo, maximo int) int {
	for {
		v, err := strconv.Atoi(ler(prompt))
		if err == nil && v >= minimo && v <= maximo {
			return v
		}
		fmt.Printf("Digite um numero de %d a %d.\n", minimo, maximo)
	}
}

// PastaChavesPadrao é a pasta de chaves usada quando o cliente não recebe -chaves
func PastaChavesPadrao() string {
	if p := os.Getenv("VAIJUNTO_CHAVES"); p != "" {
		return p
	}
	return "chaves"
}
