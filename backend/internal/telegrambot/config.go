package telegrambot

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

const MaxCommands = 12

var commandName = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)

type Command struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Reply       string `json:"reply"`
	Script      string `json:"script,omitempty"`
	Photo       []byte `json:"photo,omitempty"`
}

type Config struct {
	Builtins map[string]BuiltinCommand `json:"builtins,omitempty"`
	Welcome  string                    `json:"welcome"`
	Commands []Command                 `json:"commands"`
	Shop     *Shop                     `json:"shop,omitempty"`
}

func (c *Config) Normalize() error {
	c.Welcome = strings.TrimSpace(c.Welcome)
	if !validText(c.Welcome, 4000) {
		return errors.New("welcome text must contain 1–4000 characters")
	}
	if err := c.normalizeBuiltins(); err != nil {
		return err
	}
	if len(c.Commands) > MaxCommands {
		return fmt.Errorf("at most %d custom commands are supported", MaxCommands)
	}
	if c.Commands == nil {
		c.Commands = []Command{}
	}
	seen := map[string]bool{"start": true, "help": true}
	if c.Shop != nil {
		if err := c.Shop.normalize(); err != nil {
			return err
		}
		for _, name := range []string{"trial", "shop", "support"} {
			seen[name] = true
		}
		if len(c.Shop.Plans) > 0 {
			seen["subscription"], seen["paysupport"] = true, true
		}
	}
	for i := range c.Commands {
		command := &c.Commands[i]
		command.Name = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(command.Name), "/"))
		command.Description = strings.TrimSpace(command.Description)
		command.Reply = strings.TrimSpace(command.Reply)
		command.Script = strings.TrimSpace(command.Script)
		switch {
		case !commandName.MatchString(command.Name):
			return fmt.Errorf("command %d must use 1–32 Latin letters, digits or underscores", i+1)
		case seen[command.Name]:
			return fmt.Errorf("command /%s is already used", command.Name)
		case !validText(command.Description, 100) || strings.ContainsAny(command.Description, "\r\n"):
			return fmt.Errorf("description for /%s must contain 1–100 characters on one line", command.Name)
		case (command.Reply != "" || command.Script == "") && !validText(command.Reply, 4000):
			return fmt.Errorf("reply for /%s must contain 1–4000 characters", command.Name)
		}
		if err := validatePhoto(command.Photo); err != nil {
			return fmt.Errorf("photo for /%s: %w", command.Name, err)
		}
		if command.Script != "" {
			if _, err := compileScript(command.Script); err != nil {
				return fmt.Errorf("code for /%s: %w", command.Name, err)
			}
		}
		seen[command.Name] = true
	}
	return nil
}

func validText(value string, limit int) bool {
	return value != "" && utf8.RuneCountInString(value) <= limit
}

func commandFrom(text, username string) string {
	words := strings.Fields(text)
	if len(words) == 0 || !strings.HasPrefix(words[0], "/") {
		return ""
	}
	command := words[0]
	name, target, directed := strings.Cut(strings.TrimPrefix(strings.ToLower(command), "/"), "@")
	if directed && !strings.EqualFold(target, username) {
		return ""
	}
	return name
}

func (c Config) Reply(text, username string) string {
	name := commandFrom(text, username)
	switch name {
	case "start":
		if reply := c.builtin("start").Reply; reply != "" {
			return reply
		}
		return c.Welcome
	case "help":
		var reply strings.Builder
		if intro := c.builtin("help").Reply; intro != "" {
			reply.WriteString(intro + "\n\n")
		}
		reply.WriteString("/start\n/help")
		if c.Shop != nil {
			for _, name := range []string{"trial", "shop", "support"} {
				fmt.Fprintf(&reply, "\n/%s — %s", name, c.builtin(name).Description)
			}
		}
		if c.Shop != nil && len(c.Shop.Plans) > 0 {
			for _, name := range []string{"subscription", "paysupport"} {
				fmt.Fprintf(&reply, "\n/%s — %s", name, c.builtin(name).Description)
			}
		}
		for _, command := range c.Commands {
			fmt.Fprintf(&reply, "\n/%s — %s", command.Name, command.Description)
		}
		return reply.String()
	}
	if command, ok := c.custom(name); ok {
		return command.Reply
	}
	return ""
}
