// Pede a um nó (iniciado com -permitir-adulteracao) que adultere o próprio
// histórico e mostra como os outros nós reagiram.
// Modos: valor, recalcular e apagar (ver ledger.go)
//
// Uso: adulterar -no http://ip:9090 -modo valor|recalcular|apagar [-bloco N]
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"sort"
	"time"
)

func main() {
	no := flag.String("no", "http://127.0.0.1:9090", "endereco HTTP do no que vai adulterar o proprio historico")
	modo := flag.String("modo", "valor", "valor, recalcular ou apagar")
	bloco := flag.Int("bloco", 0, "bloco a adulterar (0 = o mais recente com uma transacao adequada)")
	flag.Parse()

	corpo, _ := json.Marshal(map[string]interface{}{"modo": *modo, "bloco": *bloco})
	cliente := &http.Client{Timeout: 30 * time.Second}
	resp, err := cliente.Post(*no+"/admin/adulterar", "application/json", bytes.NewReader(corpo))
	if err != nil {
		fmt.Println("Erro ao contatar o no:", err)
		os.Exit(1)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		fmt.Println("O no nao aceita adulteracao: inicie-o com -permitir-adulteracao")
		os.Exit(1)
	}

	var r struct {
		Descricao string            `json:"descricao"`
		Vizinhos  map[string]string `json:"vizinhos"`
		Erro      string            `json:"erro"`
	}
	json.NewDecoder(resp.Body).Decode(&r)
	if r.Erro != "" {
		fmt.Println("Erro:", r.Erro)
		os.Exit(1)
	}
	fmt.Println("Adulteracao feita no no", *no)
	fmt.Println("  ", r.Descricao)
	fmt.Println("Reacao dos outros nos ao receber o bloco adulterado:")
	enderecos := make([]string, 0, len(r.Vizinhos))
	for e := range r.Vizinhos {
		enderecos = append(enderecos, e)
	}
	sort.Strings(enderecos)
	for _, e := range enderecos {
		fmt.Printf("   %s: %s\n", e, r.Vizinhos[e])
	}
	fmt.Println("O proprio no detecta a adulteracao na proxima verificacao do historico (flag -verificacao)")
	fmt.Println("e recupera a cadeia correta dos vizinhos, sem intervencao manual.")
}
