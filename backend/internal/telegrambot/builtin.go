package telegrambot

import (
	"fmt"
	"strings"
)

type BuiltinCommand struct {
	Label       string `json:"label,omitempty"`
	Description string `json:"description,omitempty"`
	Reply       string `json:"reply,omitempty"`
	Photo       []byte `json:"photo,omitempty"`
}

var builtinCommands = []struct {
	Name, Description, Label string
}{
	{"start", "Start", ""},
	{"help", "Available commands", ""},
	{"trial", trialButton, trialButton},
	{"shop", shopButton, shopButton},
	{"support", supportButton, supportButton},
	{"subscription", "Мои подписки", ""},
	{"paysupport", "Помощь с оплатой", ""},
}

func (c Config) builtin(name string) BuiltinCommand {
	command := c.Builtins[name]
	for _, defaults := range builtinCommands {
		if defaults.Name == name {
			if command.Label == "" {
				command.Label = defaults.Label
			}
			if command.Description == "" {
				command.Description = defaults.Description
			}
			break
		}
	}
	return command
}

func (c *Config) normalizeBuiltins() error {
	used := map[string]bool{}
	for name, command := range c.Builtins {
		known := false
		for _, defaults := range builtinCommands {
			if defaults.Name == name {
				known = true
				break
			}
		}
		if !known {
			return fmt.Errorf("unknown built-in command /%s", name)
		}
		command.Label = strings.TrimSpace(command.Label)
		command.Description = strings.TrimSpace(command.Description)
		command.Reply = strings.TrimSpace(command.Reply)
		if (command.Label != "" && (!validText(command.Label, 64) || strings.ContainsAny(command.Label, "\r\n") || strings.HasPrefix(command.Label, "/"))) ||
			(command.Description != "" && (!validText(command.Description, 100) || strings.ContainsAny(command.Description, "\r\n"))) ||
			(command.Reply != "" && !validText(command.Reply, 4000)) {
			return fmt.Errorf("invalid labels or reply for /%s", name)
		}
		if err := validatePhoto(command.Photo); err != nil {
			return fmt.Errorf("photo for /%s: %w", name, err)
		}
		c.Builtins[name] = command
	}
	for _, defaults := range builtinCommands {
		if defaults.Label == "" {
			continue
		}
		label := c.builtin(defaults.Name).Label
		if used[label] {
			return fmt.Errorf("duplicate button label %q", label)
		}
		used[label] = true
	}
	return nil
}

func (c Config) menu() []menuCommand {
	menu := make([]menuCommand, 0, len(builtinCommands)+len(c.Commands))
	for i, defaults := range builtinCommands {
		if i >= 2 && c.Shop == nil {
			break
		}
		if i >= 5 && len(c.Shop.Plans) == 0 {
			break
		}
		menu = append(menu, menuCommand{defaults.Name, c.builtin(defaults.Name).Description})
	}
	for _, cmd := range c.Commands {
		menu = append(menu, menuCommand{cmd.Name, cmd.Description})
	}
	return menu
}

func (c Config) buttonCommand(text string) string {
	if c.Shop != nil {
		for _, defaults := range builtinCommands {
			if defaults.Label != "" && text == c.builtin(defaults.Name).Label {
				return defaults.Name
			}
		}
		for _, defaults := range builtinCommands {
			if defaults.Label != "" && text == defaults.Label {
				return defaults.Name
			}
		}
	}
	return ""
}

func (c Config) custom(name string) (Command, bool) {
	for _, command := range c.Commands {
		if command.Name == name {
			return command, true
		}
	}
	return Command{}, false
}

func (c Config) photo(name string) []byte {
	if command, ok := c.custom(name); ok {
		return command.Photo
	}
	return c.Builtins[name].Photo
}
