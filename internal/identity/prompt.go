package identity

import (
	"bufio"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"os"
	"strings"

	"golang.org/x/term"
)

func IsInteractive() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

func PromptSecret(label string) ([]byte, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return nil, errors.New("interactive terminal required")
	}
	fmt.Fprint(os.Stderr, label)
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return nil, errors.New("value must not be empty")
	}
	return b, nil
}

func randomIndex(n int) (int, error) {
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0, fmt.Errorf("select confirmation position: %w", err)
	}
	return int(v.Int64()), nil
}

func PromptPhrase() (string, error) {
	if !IsInteractive() {
		return "", errors.New("interactive terminal required")
	}
	fmt.Fprint(os.Stderr, "Enter the 24 recovery words, separated by single spaces: ")
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	phrase := string(b)
	if strings.ContainsAny(phrase, "\r\n") || strings.TrimSpace(phrase) != phrase {
		return "", errors.New("recovery phrase must be entered as 24 words on one line")
	}
	return phrase, nil
}

func ConfirmWords(phrase string) error {
	words := strings.Split(phrase, " ")
	if len(words) != 24 {
		return errors.New("internal recovery phrase word count is not 24")
	}
	perm := make([]int, 24)
	for i := range perm {
		perm[i] = i
	}
	// Fisher-Yates with rejection-sampled crypto randomness gives uniformly
	// selected positions without replacement.
	for i := len(perm) - 1; i > 0; i-- {
		j, err := randomIndex(i + 1)
		if err != nil {
			return err
		}
		perm[i], perm[j] = perm[j], perm[i]
	}
	positions := []int{perm[0] + 1, perm[1] + 1, perm[2] + 1}
	fmt.Fprintf(os.Stderr, "Confirm the backup by entering words at positions %d, %d, and %d: ", positions[0], positions[1], positions[2])
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		return err
	}
	answers := strings.Fields(line)
	if len(answers) != 3 {
		return errors.New("recovery word confirmation failed")
	}
	for i, pos := range positions {
		if answers[i] != words[pos-1] {
			return errors.New("recovery word confirmation failed")
		}
	}
	return nil
}
