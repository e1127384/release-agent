package approval

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

type Client interface {
	Ask(message string) (bool, error)
}

type CLIApproval struct{}

func NewCLIApproval() *CLIApproval { return &CLIApproval{} }

func (c *CLIApproval) Ask(message string) (bool, error) {
	fmt.Printf("%s [y/N]: ", message)
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil {
		return false, err
	}
	line = strings.TrimSpace(strings.ToLower(line))
	return line == "y" || line == "yes", nil
}
