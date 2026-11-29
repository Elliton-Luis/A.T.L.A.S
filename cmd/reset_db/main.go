package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"atlas/pkg/config"
	"atlas/pkg/database"
)

func main() {
	if err := run(os.Args[1:], os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("reset_db", flag.ContinueOnError)
	flags.SetOutput(out)
	local := flags.String("sqlite", "", "caminho do banco SQLite existente")
	remote := flags.String("turso", "", "host exato do banco Turso configurado")
	confirm := flags.Bool("confirmar", false, "confirma apagar os registros e recriar o esquema")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || (*local == "") == (*remote == "") || !*confirm {
		return fmt.Errorf("informe exatamente um alvo (-sqlite ou -turso) e -confirmar; use -h para ajuda")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if *local != "" {
		if err := database.ResetLocalSchema(ctx, *local); err != nil {
			return err
		}
	} else {
		cfg, err := config.Load("")
		if err != nil {
			return fmt.Errorf("não foi possível carregar a configuração Turso")
		}
		if err := database.ResetTursoSchema(ctx, cfg.TursoDatabaseURL, cfg.TursoAuthToken, *remote); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(out, "Banco limpo e esquema do ATLAS recriado.")
	return err
}
