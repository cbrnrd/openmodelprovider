package omp

import (
	"errors"
	"fmt"
)

// Validate checks the request for structural correctness before sending it
// to a provider. It returns nil if the request is valid.
func (r Request) Validate() error {
	if len(r.Messages) == 0 {
		return errors.New("messages must not be empty")
	}

	for i, m := range r.Messages {
		switch m.Role {
		case RoleSystem, RoleUser, RoleAssistant, RoleTool:
		default:
			return fmt.Errorf("messages[%d]: invalid role %q", i, m.Role)
		}

		if m.Role == RoleTool && m.ToolCallID == "" {
			return fmt.Errorf("messages[%d]: tool message requires tool_call_id", i)
		}

		if m.Role == RoleUser && !m.IsMultimodal() && m.Content == "" {
			return fmt.Errorf("messages[%d]: user message must have content", i)
		}
	}

	if r.MaxTokens < 0 {
		return errors.New("max_tokens must not be negative")
	}

	if r.Temperature != nil {
		if *r.Temperature < 0 || *r.Temperature > 2 {
			return fmt.Errorf("temperature must be between 0 and 2, got %g", *r.Temperature)
		}
	}

	if r.TopP != nil {
		if *r.TopP < 0 || *r.TopP > 1 {
			return fmt.Errorf("top_p must be between 0 and 1, got %g", *r.TopP)
		}
	}

	for i, t := range r.Tools {
		if t.Name == "" {
			return fmt.Errorf("tools[%d]: name is required", i)
		}
	}

	if r.ToolChoice != nil {
		switch r.ToolChoice.Mode {
		case ToolChoiceAuto, ToolChoiceNone, ToolChoiceRequired:
		case "":
			if r.ToolChoice.Function == "" {
				return errors.New("tool_choice: mode or function is required")
			}
		default:
			return fmt.Errorf("tool_choice: invalid mode %q", r.ToolChoice.Mode)
		}
	}

	return nil
}
