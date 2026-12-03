// Gera a configuração do consórcio: uma chave para cada empresa e o genesis.json
// com as chaves públicas (o mesmo arquivo em todos os nós).
//
// Uso: gerar-rede -empresas vaijunto,rotasul,caminhonorte -saida rede
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vaijunto/internal/blockchain"
)

func main() {
	empresas := flag.String("empresas", "vaijunto,rotasul,caminhonorte", "IDs das empresas do consorcio, separados por virgula")
	saida := flag.String("saida", "rede", "pasta onde gravar genesis.json e chaves/<empresa>.pem")
	nome := flag.String("consorcio", "VaiJunto", "nome do consorcio")
	sobrescrever := flag.Bool("sobrescrever", false, "substitui uma configuracao ja existente")
	flag.Parse()

	caminhoGenesis := filepath.Join(*saida, "genesis.json")
	if _, err := os.Stat(caminhoGenesis); err == nil && !*sobrescrever {
		fmt.Println("Ja existe", caminhoGenesis, "- use -sobrescrever para gerar outra (as cadeias antigas deixam de valer)")
		os.Exit(1)
	}

	g := blockchain.Genesis{Consorcio: *nome, Timestamp: time.Now().UnixMilli()}
	for _, id := range strings.Split(*empresas, ",") {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		chave, err := blockchain.GeraChave()
		if err != nil {
			fmt.Println("Erro ao gerar chave:", err)
			os.Exit(1)
		}
		caminho := filepath.Join(*saida, "chaves", id+".pem")
		if err := blockchain.SalvaChave(caminho, chave); err != nil {
			fmt.Println("Erro ao gravar", caminho, ":", err)
			os.Exit(1)
		}
		g.Autoridades = append(g.Autoridades, blockchain.Autoridade{ID: id, ChavePublica: blockchain.ChavePublicaHex(&chave.PublicKey)})
		fmt.Println("Chave da empresa", id, "gravada em", caminho)
	}

	dados, _ := json.MarshalIndent(g, "", "  ")
	if err := os.WriteFile(caminhoGenesis, dados, 0o644); err != nil {
		fmt.Println("Erro ao gravar", caminhoGenesis, ":", err)
		os.Exit(1)
	}
	fmt.Println("Configuracao do consorcio gravada em", caminhoGenesis)
}
