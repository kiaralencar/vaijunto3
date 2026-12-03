package blockchain

import (
	"crypto/ecdsa"
	"strings"
	"testing"
	"time"
)

// rede monta um consórcio de teste com 3 empresas e uma cadeia em memória
type rede struct {
	t       *testing.T
	g       *Genesis
	chaves  map[string]*ecdsa.PrivateKey
	blocos  []Bloco
	estado  *Estado
	relogio int64
}

func novaRede(t *testing.T) *rede {
	t.Helper()
	r := &rede{t: t, chaves: make(map[string]*ecdsa.PrivateKey)}
	g := &Genesis{Consorcio: "teste", Timestamp: 1}
	for _, id := range []string{"alfa", "beta", "gama"} {
		k, err := GeraChave()
		if err != nil {
			t.Fatal(err)
		}
		r.chaves[id] = k
		g.Autoridades = append(g.Autoridades, Autoridade{ID: id, ChavePublica: ChavePublicaHex(&k.PublicKey)})
	}
	r.g = g
	r.blocos = []Bloco{g.Bloco()}
	r.estado = g.EstadoInicial()
	r.relogio = time.Date(2026, 12, 1, 10, 0, 0, 0, fusoConsorcio).UnixMilli()
	return r
}

// bloco fecha um bloco com as transações, assinado pela empresa da vez
func (r *rede) bloco(txs ...Transacao) error {
	r.t.Helper()
	r.relogio += 1000
	validador := r.g.OrdemDeProducao(r.blocos)[0]
	b, err := NovoBloco(r.blocos[len(r.blocos)-1], txs, validador, r.chaves[validador], r.relogio)
	if err != nil {
		r.t.Fatal(err)
	}
	st := r.estado.Clone()
	if err := r.g.ValidaBloco(r.blocos, b, st, 0); err != nil {
		return err
	}
	r.blocos = append(r.blocos, b)
	r.estado = st
	return nil
}

func (r *rede) deveAceitar(txs ...Transacao) {
	r.t.Helper()
	if err := r.bloco(txs...); err != nil {
		r.t.Fatalf("bloco recusado: %v", err)
	}
}

func (r *rede) deveRecusar(trecho string, txs ...Transacao) {
	r.t.Helper()
	err := r.bloco(txs...)
	if err == nil || !strings.Contains(err.Error(), trecho) {
		r.t.Fatalf("esperado erro contendo %q, obtido %v", trecho, err)
	}
}

func tx(t *testing.T, chave *ecdsa.PrivateKey, tipo string, dados interface{}) Transacao {
	t.Helper()
	tr, err := NovaTransacao(chave, tipo, dados)
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

// registra cria um usuário na empresa dada e devolve a chave e o endereço
func (r *rede) registra(empresa, nome, cpf string) (*ecdsa.PrivateKey, string) {
	r.t.Helper()
	k, _ := GeraChave()
	t := tx(r.t, k, TipoRegistro, DadosRegistro{Nome: nome, Empresa: empresa, Documento: HashDocumento(cpf)})
	if err := t.Coassina(r.chaves[empresa]); err != nil {
		r.t.Fatal(err)
	}
	r.deveAceitar(t)
	return k, t.Autor()
}

func (r *rede) deposita(empresa, destino string, valor int64) {
	r.t.Helper()
	r.deveAceitar(tx(r.t, r.chaves[empresa], TipoDeposito, DadosDeposito{Destino: destino, Valor: valor}))
}

func bloqueio(t *testing.T, chave *ecdsa.PrivateKey, data string, motorista string, valor int64) Transacao {
	return tx(t, chave, TipoBloqueio, DadosBloqueio{
		Data:      data,
		ValidoAte: 90,
		Itens:     []ItemBloqueio{{Empresa: "beta", CaronaID: "beta-C1", Motorista: motorista, Valor: valor}},
	})
}

// Uma transação alterada depois de assinada é recusada, assim como uma
// assinada por outra chave
func TestAssinatura(t *testing.T) {
	k, _ := GeraChave()
	outra, _ := GeraChave()
	tr := tx(t, k, TipoDeposito, DadosDeposito{Destino: "x", Valor: 10})
	if err := tr.Verifica(); err != nil {
		t.Fatalf("transacao legitima recusada: %v", err)
	}
	alterada := tr
	alterada.Dados = []byte(`{"destino":"x","valor":99999}`)
	if alterada.Verifica() == nil {
		t.Fatal("transacao alterada aceita")
	}
	forjada := tr
	forjada.ChavePublica = ChavePublicaHex(&outra.PublicKey)
	forjada.ID = forjada.CalculaID()
	if forjada.Verifica() == nil {
		t.Fatal("transacao com a chave de outro aceita sem a assinatura dele")
	}
}

// Fluxo completo: registro, depósito, bloqueio, liberação e avaliação; e as recusas
func TestFluxoFinanceiroEReputacao(t *testing.T) {
	r := novaRede(t)
	kPass, pass := r.registra("alfa", "ana", "111.111.111-11")
	kMot, mot := r.registra("beta", "bruno", "222.222.222-22")

	r.deveRecusar("so emite creditos para os seus proprios", tx(t, r.chaves["beta"], TipoDeposito, DadosDeposito{Destino: pass, Valor: 100}))
	r.deveRecusar("so as empresas", tx(t, kMot, TipoDeposito, DadosDeposito{Destino: mot, Valor: 100}))
	r.deposita("alfa", pass, 5000)

	// Gasto duplo: dois bloqueios que somam mais que o saldo não entram juntos
	b1 := bloqueio(t, kPass, "10/12/2026", mot, 3000)
	b2 := bloqueio(t, kPass, "10/12/2026", mot, 2500)
	r.deveRecusar("saldo insuficiente", b1, b2)
	r.deveAceitar(b1)
	r.deveRecusar("saldo insuficiente", b2)
	if r.estado.Saldos[pass] != 2000 || r.estado.Bloqueado(pass) != 3000 {
		t.Fatalf("saldo %d / bloqueado %d", r.estado.Saldos[pass], r.estado.Bloqueado(pass))
	}

	// Avaliar antes de concluir a viagem é recusado
	r.deveRecusar("nao foi concluida", tx(t, kPass, TipoAvaliacao, DadosAvaliacao{Bloqueio: b1.ID, Avaliado: mot, Nota: 5}))
	// O motorista não libera antes do dia da viagem
	r.deveRecusar("depois do dia da viagem", tx(t, kMot, TipoLiberacao, DadosReferencia{Bloqueio: b1.ID}))
	// Repetir a mesma transação (replay) é recusado
	lib := tx(t, kPass, TipoLiberacao, DadosReferencia{Bloqueio: b1.ID})
	r.deveAceitar(lib)
	r.deveRecusar("repetida", lib)
	if r.estado.Saldos[mot] != 3000 {
		t.Fatalf("motorista deveria ter 3000, tem %d", r.estado.Saldos[mot])
	}

	// Avaliação: só uma vez, e um terceiro não pode avaliar
	kOutro, _ := r.registra("gama", "carlos", "333.333.333-33")
	r.deveRecusar("so quem participou", tx(t, kOutro, TipoAvaliacao, DadosAvaliacao{Bloqueio: b1.ID, Avaliado: mot, Nota: 1}))
	r.deveAceitar(tx(t, kPass, TipoAvaliacao, DadosAvaliacao{Bloqueio: b1.ID, Avaliado: mot, Nota: 4}))
	r.deveRecusar("ja foi avaliada", tx(t, kPass, TipoAvaliacao, DadosAvaliacao{Bloqueio: b1.ID, Avaliado: mot, Nota: 1}))

	// Migração: o mesmo CPF noutra empresa continua com o histórico
	_, novaConta := r.registra("gama", "bruno2", "222.222.222-22")
	_, resumo, _ := r.estado.Reputacao(novaConta)
	if resumo.Avaliacoes != 1 || resumo.Media != 4 || resumo.Contas != 2 {
		t.Fatalf("historico nao acompanhou a pessoa: %+v", resumo)
	}
}

// Regras de cancelamento: antes do dia devolve tudo; no dia retém 50% e marca
// cancelamento tardio; depois do dia não é permitido
func TestRegrasDeCancelamento(t *testing.T) {
	r := novaRede(t)
	kPass, pass := r.registra("alfa", "ana", "11111111111")
	_, mot := r.registra("beta", "bruno", "22222222222")
	r.deposita("alfa", pass, 10000)

	hoje := DiaDe(r.relogio).Format("02/01/2006")
	amanha := DiaDe(r.relogio).AddDate(0, 0, 1).Format("02/01/2006")
	ontem := DiaDe(r.relogio).AddDate(0, 0, -1).Format("02/01/2006")

	antes := bloqueio(t, kPass, amanha, mot, 1000)
	noDia := bloqueio(t, kPass, hoje, mot, 1000)
	depois := bloqueio(t, kPass, ontem, mot, 1000)
	r.deveAceitar(antes, noDia, depois)

	r.deveRecusar("so o passageiro", tx(t, r.chaves["alfa"], TipoCancelamento, DadosReferencia{Bloqueio: antes.ID}))
	r.deveAceitar(tx(t, kPass, TipoCancelamento, DadosReferencia{Bloqueio: antes.ID}))
	r.deveAceitar(tx(t, kPass, TipoCancelamento, DadosReferencia{Bloqueio: noDia.ID}))
	r.deveRecusar("ja aconteceu", tx(t, kPass, TipoCancelamento, DadosReferencia{Bloqueio: depois.ID}))

	// 10000 - 3000 bloqueados + 1000 (devolução integral) + 500 (metade)
	if r.estado.Saldos[pass] != 8500 || r.estado.Saldos[mot] != 500 {
		t.Fatalf("passageiro %d (esperado 8500), motorista %d (esperado 500)", r.estado.Saldos[pass], r.estado.Saldos[mot])
	}
	if _, resumo, _ := r.estado.Reputacao(pass); resumo.CancelamentosTardios != 1 {
		t.Fatalf("cancelamento tardio nao registrado: %+v", resumo)
	}
}

// Cancelar a carona devolve tudo a cada itinerário afetado e impede novos bloqueios
func TestCancelamentoDaCarona(t *testing.T) {
	r := novaRede(t)
	kPass, pass := r.registra("alfa", "ana", "11111111111")
	kMot, mot := r.registra("beta", "bruno", "22222222222")
	kIntruso, _ := r.registra("gama", "intruso", "33333333333")
	r.deposita("alfa", pass, 5000)
	b := bloqueio(t, kPass, "10/12/2026", mot, 2000)
	r.deveAceitar(b)

	// Outro usuário "cancelar" a carona não afeta os bloqueios do motorista verdadeiro
	r.deveAceitar(tx(t, kIntruso, TipoCancelamentoCarona, DadosCancelamentoCarona{CaronaID: "beta-C1", Data: "10/12/2026"}))
	if r.estado.Bloqueios[b.ID].Situacao != Aberto {
		t.Fatal("cancelamento de terceiro afetou o bloqueio")
	}
	r.deveAceitar(tx(t, kMot, TipoCancelamentoCarona, DadosCancelamentoCarona{CaronaID: "beta-C1", Data: "10/12/2026"}))
	if r.estado.Saldos[pass] != 5000 || r.estado.Bloqueios[b.ID].Situacao != Cancelado {
		t.Fatal("devolucao integral nao aplicada")
	}
	r.deveRecusar("ja foi cancelada", bloqueio(t, kPass, "10/12/2026", mot, 100))
}

// As três formas de adulterar o histórico são detectadas pela validação da cadeia
func TestAdulteracaoDoHistorico(t *testing.T) {
	r := novaRede(t)
	kPass, pass := r.registra("alfa", "ana", "11111111111")
	_, mot := r.registra("beta", "bruno", "22222222222")
	r.deposita("alfa", pass, 5000)
	b := bloqueio(t, kPass, "10/12/2026", mot, 1000)
	r.deveAceitar(b)
	r.deveAceitar(tx(t, kPass, TipoLiberacao, DadosReferencia{Bloqueio: b.ID}))
	r.deveAceitar(tx(t, kPass, TipoAvaliacao, DadosAvaliacao{Bloqueio: b.ID, Avaliado: mot, Nota: 1}))

	if res := r.g.ValidaCadeia(r.blocos, 0); res.Erro != nil {
		t.Fatalf("cadeia legitima recusada: %v", res.Erro)
	}
	copia := func() []Bloco {
		c := make([]Bloco, len(r.blocos))
		for i, b := range r.blocos {
			c[i] = b
			c[i].Transacoes = append([]Transacao(nil), b.Transacoes...)
		}
		return c
	}
	indiceDeposito := 3

	// 1) Altera um valor e não refaz nada: o hash não confere
	c := copia()
	c[indiceDeposito].Transacoes[0].Dados = []byte(`{"destino":"` + pass + `","valor":999999}`)
	if res := r.g.ValidaCadeia(c, 0); res.Erro == nil || res.Validos != indiceDeposito {
		t.Fatalf("alteracao simples nao detectada: %+v", res.Erro)
	}

	// 2) Altera e recalcula hashes e assinaturas com a própria chave (empresa
	// alfa): a transação perde a assinatura válida e os blocos dos outros não
	// podem ser reassinados por ela
	c = copia()
	tr := &c[indiceDeposito].Transacoes[0]
	tr.Dados = []byte(`{"destino":"` + pass + `","valor":999999}`)
	tr.ID = tr.CalculaID()
	for i := indiceDeposito; i < len(c); i++ {
		c[i].HashAnterior = c[i-1].Hash
		c[i].Validador = "alfa"
		c[i].Sela(r.chaves["alfa"])
	}
	if res := r.g.ValidaCadeia(c, 0); res.Erro == nil {
		t.Fatal("adulteracao recalculada nao detectada")
	} else {
		t.Logf("recalculada: %v", res.Erro)
	}

	// 3) Apaga a avaliação (último bloco) e reassina: a empresa alfa não pode
	// assinar dois blocos seguidos; e, mesmo sendo válida, a cadeia não pesa mais
	c = copia()
	ultimo := len(c) - 1
	c[ultimo].Transacoes = nil
	c[ultimo].Validador = "alfa"
	c[ultimo].Sela(r.chaves["alfa"])
	res := r.g.ValidaCadeia(c, 0)
	original := r.g.ValidaCadeia(r.blocos, 0)
	if res.Erro == nil && res.Peso > original.Peso {
		t.Fatal("cadeia sem a avaliacao venceria a original")
	}
	t.Logf("apagada: erro=%v peso=%d (original %d)", res.Erro, res.Peso, original.Peso)
}

// O bloqueio só entra na cadeia até o bloco indicado na validade
func TestValidadeDoBloqueio(t *testing.T) {
	r := novaRede(t)
	kPass, pass := r.registra("alfa", "ana", "11111111111")
	_, mot := r.registra("beta", "bruno", "22222222222")
	r.deposita("alfa", pass, 5000)
	vencido := tx(t, kPass, TipoBloqueio, DadosBloqueio{Data: "10/12/2026", ValidoAte: len(r.blocos) - 1,
		Itens: []ItemBloqueio{{CaronaID: "beta-C1", Motorista: mot, Valor: 100}}})
	r.deveRecusar("fora da validade", vencido)
	longo := tx(t, kPass, TipoBloqueio, DadosBloqueio{Data: "10/12/2026", ValidoAte: len(r.blocos) + 500,
		Itens: []ItemBloqueio{{CaronaID: "beta-C1", Motorista: mot, Valor: 100}}})
	r.deveRecusar("longa demais", longo)
	r.deveAceitar(tx(t, kPass, TipoBloqueio, DadosBloqueio{Data: "10/12/2026", ValidoAte: len(r.blocos),
		Itens: []ItemBloqueio{{CaronaID: "beta-C1", Motorista: mot, Valor: 100}}}))
}

// Uma empresa sozinha não assina dois blocos seguidos (com 3 empresas)
func TestAlternanciaDasEmpresas(t *testing.T) {
	r := novaRede(t)
	r.registra("alfa", "ana", "11111111111")
	quem := r.blocos[1].Validador
	b, _ := NovoBloco(r.blocos[1], nil, quem, r.chaves[quem], r.relogio+1000)
	if err := r.g.ValidaBloco(r.blocos, b, r.estado.Clone(), 0); err == nil {
		t.Fatal("mesma empresa assinou dois blocos seguidos")
	}
	if ordem := r.g.OrdemDeProducao(r.blocos); len(ordem) != 2 {
		t.Fatalf("esperadas 2 empresas aptas, obtidas %v", ordem)
	}
}
