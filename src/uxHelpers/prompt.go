package uxHelpers

import (
	"context"

	"github.com/zeropsio/zcli/src/uxBlock"
	"github.com/zeropsio/zcli/src/uxBlock/models/prompt"
)

func YesNoPrompt(
	ctx context.Context,
	question string,
	opts ...prompt.Option,
) (bool, error) {
	choice, err := ChoicePrompt(ctx, question, []string{"NO", "YES"}, opts...)
	return choice == 1, err
}

// ChoicePrompt returns the index of the chosen answer.
func ChoicePrompt(
	ctx context.Context,
	question string,
	choices []string,
	opts ...prompt.Option,
) (int, error) {
	return uxBlock.Run(
		prompt.NewRoot(
			ctx,
			question,
			choices,
			opts...,
		),
		prompt.GetChoiceCursor,
	)
}
