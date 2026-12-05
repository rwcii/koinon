package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/rwcii/koinon/internal/core"
)

// decisionInventory walks in-progress summaries for cleanup review. Each line is a
// candidate for verification at its observed revision.
func decisionInventory(ctx context.Context, out io.Writer, address, secret string, query map[string]any) error {
	query["filter"] = "in_progress"
	query["limit"] = 100
	repository, _ := query["repository"].(string)
	encoder := json.NewEncoder(out)
	var after int64
	for {
		query["after"] = after
		data, err := core.Call(ctx, address, secret, "/v1/decisions/list", query)
		if err != nil {
			return err
		}
		var reply struct {
			Result *core.DecisionPage `json:"result"`
		}
		if err := json.Unmarshal(data, &reply); err != nil {
			return err
		}
		if reply.Result == nil {
			return fmt.Errorf("decision inventory reply has no summary page")
		}
		page := reply.Result
		if page.More && (page.NextAfter == nil || *page.NextAfter <= after) {
			return fmt.Errorf("decision inventory cursor did not advance")
		}
		for _, item := range page.Items {
			if item.State != "in_progress" || (repository != "" && item.AuthorRepository != repository) {
				return fmt.Errorf("decision inventory reply is outside the requested scope")
			}
			if err := encoder.Encode(item); err != nil {
				return err
			}
		}
		if !page.More {
			return nil
		}
		after = *page.NextAfter
	}
}
