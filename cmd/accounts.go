package cmd

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/mailtd/mailtd-cli/internal/color"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

var accountsCmd = &cobra.Command{
	Use:   "accounts",
	Short: "List saved mailboxes or manage personal mailboxes",
	Long: `Run 'mailtd accounts' for locally saved mailboxes. An asterisk marks the
active one. Use 'mailtd accounts list' for mailbox history on the server.`,
	Example: `  mailtd accounts
  mailtd accounts switch
  mailtd accounts list --page-size 10`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(cfg.Mailboxes) == 0 {
			fmt.Println("No saved mailboxes. Use 'mailtd create' or 'mailtd quick' to add one.")
			return nil
		}
		for addr := range cfg.Mailboxes {
			if addr == cfg.ActiveMailbox {
				fmt.Printf("%s %s\n", color.Green("*"), color.Bold(addr))
			} else {
				fmt.Printf("  %s\n", addr)
			}
		}
		return nil
	},
}

func init() {
	rootCmd.AddCommand(accountsCmd)

	var pageSize int
	var cursor, query string
	list := &cobra.Command{
		Use:   "list",
		Short: "List personal mailbox history",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("page-size") && pageSize <= 0 {
				return usageError("--page-size must be positive")
			}
			api, err := apiClient("personal")
			if err != nil {
				return err
			}
			data, err := api.ListHistoryMailboxes(cmd.Context(), pageSize, cursor, query)
			return writeResult(cmd, data, err)
		},
	}
	list.Flags().IntVar(&pageSize, "page-size", 0, "Number of mailboxes per page")
	list.Flags().StringVar(&cursor, "cursor", "", "Pagination cursor")
	list.Flags().StringVar(&query, "q", "", "Search mailbox addresses")
	accountsCmd.AddCommand(list)

	var address, password string
	create := &cobra.Command{
		Use:   "create [address] --password <password>",
		Short: "Create a password-protected personal mailbox",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			addr := strings.TrimSpace(address)
			if len(args) == 1 {
				if addr != "" {
					return usageError("specify the address either positionally or with --address")
				}
				addr = strings.TrimSpace(args[0])
			}
			if addr == "" || password == "" {
				return usageError("mailtd accounts create requires <address> --password <password>")
			}
			api, err := apiClient("personal")
			if err != nil {
				return err
			}
			data, err := api.CreateAccount(cmd.Context(), addr, password)
			return writeResult(cmd, data, err)
		},
	}
	create.Flags().StringVar(&address, "address", "", "Mailbox address (instead of a positional address)")
	create.Flags().StringVar(&password, "password", "", "Mailbox password")
	accountsCmd.AddCommand(create)

	accountsCmd.AddCommand(&cobra.Command{
		Use:   "get <account_id>",
		Short: "Fetch mailbox metadata and quota",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, err := personalAccountClient(args[0])
			if err != nil {
				return err
			}
			data, err := api.GetAccount(cmd.Context(), args[0])
			return writeResult(cmd, data, err)
		},
	})

	accountsCmd.AddCommand(&cobra.Command{
		Use:   "switch [address]",
		Short: "Switch active mailbox",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				addr := args[0]
				if _, ok := cfg.Mailboxes[addr]; !ok {
					return fmt.Errorf("mailbox %s not found, use 'mailtd accounts' to list saved mailboxes", addr)
				}
				cfg.ActiveMailbox = addr
				if err := cfg.Save(); err != nil {
					return fmt.Errorf("saving config: %w", err)
				}
				fmt.Printf("Switched to: %s\n", color.Green(addr))
				return nil
			}

			// No argument: interactive picker
			if len(cfg.Mailboxes) == 0 {
				return fmt.Errorf("no saved mailboxes")
			}
			if !term.IsTerminal(int(os.Stdin.Fd())) {
				return fmt.Errorf("address required")
			}

			// Build sorted list
			addrs := make([]string, 0, len(cfg.Mailboxes))
			for addr := range cfg.Mailboxes {
				addrs = append(addrs, addr)
			}
			sort.Strings(addrs)

			selected := 0
			// Pre-select current active
			for i, a := range addrs {
				if a == cfg.ActiveMailbox {
					selected = i
					break
				}
			}

			oldState, err := term.MakeRaw(int(os.Stdin.Fd()))
			if err != nil {
				return fmt.Errorf("failed to set raw mode: %w", err)
			}
			defer term.Restore(int(os.Stdin.Fd()), oldState)

			renderAccounts := func() {
				fmt.Print("\033[2J\033[H")
				fmt.Printf("Switch mailbox  (%s/%s move, %s select, %s cancel)\r\n\r\n",
					color.Bold("↑"), color.Bold("↓"), color.Bold("Enter"), color.Bold("q"))
				for i, addr := range addrs {
					active := "  "
					if addr == cfg.ActiveMailbox {
						active = color.Green("* ")
					}
					if i == selected {
						fmt.Printf("%s%s%s\r\n", color.Green("> "), active, color.Bold(addr))
					} else {
						fmt.Printf("  %s%s\r\n", active, addr)
					}
				}
				fmt.Printf("\r\n%s\r\n", color.Dim(fmt.Sprintf("%d mailboxes", len(addrs))))
			}

			renderAccounts()

			buf := make([]byte, 3)
			for {
				n, err := os.Stdin.Read(buf)
				if err != nil {
					return nil
				}
				count := len(addrs)
				if n == 1 {
					switch buf[0] {
					case 'q', 3:
						fmt.Print("\033[2J\033[H")
						return nil
					case 13: // Enter
						addr := addrs[selected]
						cfg.ActiveMailbox = addr
						if err := cfg.Save(); err != nil {
							return fmt.Errorf("saving config: %w", err)
						}
						fmt.Print("\033[2J\033[H")
						fmt.Printf("Switched to: %s\r\n", color.Green(addr))
						return nil
					case 'k':
						if selected > 0 {
							selected--
						}
						renderAccounts()
					case 'j':
						if selected < count-1 {
							selected++
						}
						renderAccounts()
					}
				}
				if n == 3 && buf[0] == 27 && buf[1] == 91 {
					switch buf[2] {
					case 65:
						if selected > 0 {
							selected--
						}
						renderAccounts()
					case 66:
						if selected < count-1 {
							selected++
						}
						renderAccounts()
					}
				}
			}
		},
	})

	accountsCmd.AddCommand(&cobra.Command{
		Use:   "remove <address>",
		Short: "Remove a saved mailbox",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			addr := args[0]
			if _, ok := cfg.Mailboxes[addr]; !ok {
				return fmt.Errorf("mailbox %s not found", addr)
			}
			cfg.RemoveMailbox(addr)
			if err := cfg.Save(); err != nil {
				return fmt.Errorf("saving config: %w", err)
			}
			fmt.Printf("Removed: %s\n", addr)
			return nil
		},
	})
}
