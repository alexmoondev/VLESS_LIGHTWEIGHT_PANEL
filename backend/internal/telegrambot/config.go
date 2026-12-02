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
}

type Config struct {
	Welcome  string    `json:"welcome"`
	Commands []Command `json:"commands"`
}

func (c *Config) Normalize() error {
	c.Welcome = strings.TrimSpace(c.Welcome)
	if !validText(c.Welcome, 4000) {
		return errors.New("welcome text must contain 1–4000 characters")
	}
	if len(c.Commands) > MaxCommands {
		return fmt.Errorf("at most %d custom commands are supported", MaxCommands)
	}
	if c.Commands == nil {
		c.Commands = []Command{}
	}
	seen := map[string]bool{"start": true, "help": true}
	for i := range c.Commands {
		command := &c.Commands[i]
		command.Name = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(command.Name), "/"))
		command.Description = strings.TrimSpace(command.Description)
		command.Reply = strings.TrimSpace(command.Reply)
		switch {
		case !commandName.MatchString(command.Name):
			return fmt.Errorf("command %d must use 1–32 Latin letters, digits or underscores", i+1)
		case seen[command.Name]:
			return fmt.Errorf("command /%s is already used", command.Name)
		case !validText(command.Description, 100) || strings.ContainsAny(command.Description, "\r\n"):
			return fmt.Errorf("description for /%s must contain 1–100 characters on one line", command.Name)
		case !validText(command.Reply, 4000):
			return fmt.Errorf("reply for /%s must contain 1–4000 characters", command.Name)
		}
		seen[command.Name] = true
	}
	return nil
}

func validText(value string, limit int) bool {
	return value != "" && utf8.RuneCountInString(value) <= limit
}

func (c Config) Reply(text, username string) string {
	words := strings.Fields(text)
	if len(words) == 0 || !strings.HasPrefix(words[0], "/") {
		return ""
	}
	command := words[0]
	name, target, directed := strings.Cut(strings.TrimPrefix(strings.ToLower(command), "/"), "@")
	if directed && !strings.EqualFold(target, username) {
		return ""
	}
	switch name {
	case "start":
		return c.Welcome
	case "help":
		var reply strings.Builder
		reply.WriteString("/start\n/help")
		for _, command := range c.Commands {
			fmt.Fprintf(&reply, "\n/%s — %s", command.Name, command.Description)
		}
		return reply.String()
	}
	for _, command := range c.Commands {
		if command.Name == name {
			return command.Reply
		}
	}
	return ""
}
