// Consenso por Prova de Autoridade (PoA) e validação da cadeia.
// Só as empresas do gênese assinam blocos, em rodízio pela altura do bloco.
// Uma empresa não assina de novo dentro da janela de N/2 blocos, então a cadeia
// só avança com a maioria das empresas ativas. Vale a cadeia de maior peso
// (bloco na vez = 2, fora da vez = 1).
package blockchain

import (
	"errors"
	"fmt"
	"time"
)

// Tolerância pra diferença de relógio entre as máquinas (as regras de data só usam o dia)
const ToleranciaRelogio = 10 * time.Minute

// MaxTransacoesPorBloco limita o tamanho de um bloco
const MaxTransacoesPorBloco = 500

// ErroBloco indica em que bloco a validação falhou
type ErroBloco struct {
	Indice int
	Motivo error
}

func (e *ErroBloco) Error() string {
	return fmt.Sprintf("bloco %d: %v", e.Indice, e.Motivo)
}

// Quantos blocos anteriores a mesma empresa não pode ter assinado (N/2)
func (g *Genesis) JanelaRecentes() int {
	return len(g.Autoridades) / 2
}

// DaVez devolve a empresa da vez para o bloco de índice dado
func (g *Genesis) DaVez(indice int) string {
	return g.Autoridades[indice%len(g.Autoridades)].ID
}

// Peso de um bloco: 2 se assinado pela empresa da vez, 1 se fora da vez
func (g *Genesis) Peso(b Bloco) int64 {
	if b.Indice == 0 {
		return 0
	}
	if g.DaVez(b.Indice) == b.Validador {
		return 2
	}
	return 1
}

// assinouRecentemente indica se a empresa assinou algum dos últimos blocos da janela
func (g *Genesis) assinouRecentemente(cadeia []Bloco, empresa string) bool {
	for i := len(cadeia) - 1; i >= 1 && i >= len(cadeia)-g.JanelaRecentes(); i-- {
		if cadeia[i].Validador == empresa {
			return true
		}
	}
	return false
}

// Empresas que podem assinar o próximo bloco, a começar pela da vez
func (g *Genesis) OrdemDeProducao(cadeia []Bloco) []string {
	n := len(g.Autoridades)
	proximo := len(cadeia)
	var ordem []string
	for k := 0; k < n; k++ {
		id := g.Autoridades[(proximo+k)%n].ID
		if !g.assinouRecentemente(cadeia, id) {
			ordem = append(ordem, id)
		}
	}
	return ordem
}

// Valida o bloco como continuação da cadeia e aplica as transações no estado
// (quem chama passa uma cópia). agora = 0 desliga o teste de horário no futuro
func (g *Genesis) ValidaBloco(cadeia []Bloco, b Bloco, estado *Estado, agora int64) error {
	anterior := cadeia[len(cadeia)-1]
	falha := func(formato string, args ...interface{}) error {
		return &ErroBloco{Indice: b.Indice, Motivo: fmt.Errorf(formato, args...)}
	}

	// Ligação com o bloco anterior
	if b.Indice != anterior.Indice+1 {
		return falha("indice %d fora de ordem (esperado %d)", b.Indice, anterior.Indice+1)
	}
	if b.HashAnterior != anterior.Hash {
		return falha("hash anterior nao confere com o bloco %d (a cadeia foi quebrada)", anterior.Indice)
	}
	// Integridade do conteúdo
	if b.Hash != b.CalculaHash() {
		return falha("hash nao corresponde ao conteudo (bloco adulterado)")
	}
	// Assinado por uma empresa do consórcio
	autoridade, ok := g.Autoridade(b.Validador)
	if !ok {
		return falha("validador %q nao e uma empresa do consorcio", b.Validador)
	}
	if !VerificaHash(autoridade.ChavePublica, b.Hash, b.Assinatura) {
		return falha("assinatura do bloco nao pertence a %s", b.Validador)
	}
	// Horário depois do anterior e não muito no futuro
	if b.Timestamp <= anterior.Timestamp {
		return falha("horario anterior ao do bloco %d", anterior.Indice)
	}
	if agora > 0 && b.Timestamp > agora+ToleranciaRelogio.Milliseconds() {
		return falha("horario no futuro")
	}
	// Mesma empresa não assina blocos seguidos
	if g.assinouRecentemente(cadeia, b.Validador) {
		return falha("%s assinou um dos ultimos %d bloco(s) e nao pode assinar este", b.Validador, g.JanelaRecentes())
	}
	if len(b.Transacoes) > MaxTransacoesPorBloco {
		return falha("transacoes demais")
	}
	// Cada transação precisa passar nas regras de negócio
	for _, t := range b.Transacoes {
		if err := estado.Aplica(t, b.Timestamp, b.Indice); err != nil {
			return falha("transacao %s (%s) invalida: %v", Abrevia(t.ID), t.Tipo, err)
		}
	}
	return nil
}

// ResultadoValidacao é o resultado de validar uma cadeia inteira
type ResultadoValidacao struct {
	Estado  *Estado // Estado ao fim do maior prefixo válido
	Peso    int64   // Peso do maior prefixo válido
	Validos int     // Quantos blocos (contando o gênese) formam o prefixo válido
	Erro    error   // Primeiro problema encontrado (nil se a cadeia toda é válida)
}

// Revalida a cadeia desde o gênese. Se achar erro, devolve o estado do maior
// prefixo válido
func (g *Genesis) ValidaCadeia(blocos []Bloco, agora int64) ResultadoValidacao {
	inicial := g.EstadoInicial()
	if len(blocos) == 0 {
		return ResultadoValidacao{Estado: inicial, Erro: errors.New("cadeia vazia")}
	}
	genese := g.Bloco()
	if blocos[0].Hash != genese.Hash || blocos[0].HashAnterior != genese.HashAnterior {
		return ResultadoValidacao{Estado: inicial, Erro: &ErroBloco{Indice: 0, Motivo: errors.New("bloco genese diferente do consorcio")}}
	}

	estado := inicial
	var peso int64
	for i := 1; i < len(blocos); i++ {
		if err := g.ValidaBloco(blocos[:i], blocos[i], estado, agora); err != nil {
			// O estado ficou pela metade, então refaz o prefixo válido
			anterior := g.ValidaCadeia(blocos[:i], agora)
			anterior.Erro = err
			return anterior
		}
		peso += g.Peso(blocos[i])
	}
	return ResultadoValidacao{Estado: estado, Peso: peso, Validos: len(blocos)}
}
