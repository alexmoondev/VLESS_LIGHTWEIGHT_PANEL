package telegrambot

import (
	"context"
	"errors"
	"strings"

	"github.com/google/cel-go/cel"
)

var commandEnv = func() *cel.Env {
	env, err := cel.NewEnv(
		cel.Variable("command", cel.StringType),
		cel.Variable("args", cel.ListType(cel.StringType)),
		cel.Variable("text", cel.StringType),
		cel.Variable("user_id", cel.IntType),
	)
	if err != nil {
		panic(err)
	}
	return env
}()

func compileScript(source string) (cel.Program, error) {
	if len(source) > 4000 {
		return nil, errors.New("command code must contain at most 4000 bytes")
	}
	ast, issues := commandEnv.Compile(source)
	if issues.Err() != nil {
		return nil, issues.Err()
	}
	if !ast.OutputType().IsExactType(cel.StringType) {
		return nil, errors.New("command code must return a string")
	}
	return commandEnv.Program(ast, cel.CostLimit(10000), cel.InterruptCheckFrequency(16))
}

func evalScript(ctx context.Context, program cel.Program, text, username string, userID int64) (string, error) {
	words := strings.Fields(text)
	args := []string{}
	if len(words) > 0 {
		args = words[1:]
	}
	value, _, err := program.ContextEval(ctx, map[string]any{
		"command": commandFrom(text, username), "args": args, "text": text, "user_id": userID,
	})
	if err != nil {
		return "", err
	}
	reply, _ := value.Value().(string)
	reply = strings.TrimSpace(reply)
	if !validText(reply, 4000) {
		return "", errors.New("the script must return 1–4000 characters")
	}
	return reply, nil
}

func PreviewScript(ctx context.Context, source, text string) (string, error) {
	program, err := compileScript(strings.TrimSpace(source))
	if err != nil {
		return "", err
	}
	return evalScript(ctx, program, text, "", 123456789)
}
