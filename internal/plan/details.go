package plan

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"reflect"
	"slices"
	"sort"
	"strings"
)

// Detail is a planned change with the names, never the values, of the top-level
// attributes that change. For a replacement they are the ones that force it, if
// the plan says.
type Detail struct {
	Change
	Attributes []string
	// Previous is the address the resource had before it was moved, if any.
	Previous string
}

// Details is what impact analysis needs from a plan.
type Details struct {
	Changes []Detail
	// Partial means that Terraform says there is more to do than the plan lists,
	// as after -target or a deferred change.
	Partial bool
}

// changed decodes one change, compares the values and drops them.
type changed struct {
	Actions    []string
	Attributes []string
}

func (c *changed) UnmarshalJSON(data []byte) error {
	var raw struct {
		Actions []string                   `json:"actions"`
		Before  map[string]json.RawMessage `json:"before"`
		After   map[string]json.RawMessage `json:"after"`
		Unknown map[string]json.RawMessage `json:"after_unknown"`
		Replace [][]any                    `json:"replace_paths"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	c.Actions = raw.Actions
	names := map[string]bool{}
	for _, path := range raw.Replace {
		if len(path) > 0 {
			if name, ok := path[0].(string); ok {
				names[name] = true
			}
		}
	}
	if len(names) > 0 {
		c.Attributes = slices.Sorted(maps.Keys(names))
		return nil
	}
	for name, value := range raw.After {
		names[name] = !same(raw.Before[name], value)
	}
	for name, value := range raw.Before {
		if _, ok := raw.After[name]; !ok {
			names[name] = !same(value, nil)
		}
	}
	for name, value := range raw.Unknown {
		names[name] = names[name] || holdsTrue(value)
	}
	for name, differs := range names {
		if differs {
			c.Attributes = append(c.Attributes, name)
		}
	}
	sort.Strings(c.Attributes)
	return nil
}

// same compares JSON values, not their spelling. A missing value is null.
func same(a, b json.RawMessage) bool {
	x, xOK := value(a)
	y, yOK := value(b)
	return xOK && yOK && reflect.DeepEqual(x, y)
}

func value(raw json.RawMessage) (any, bool) {
	if len(raw) == 0 {
		return nil, true
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	var out any
	err := decoder.Decode(&out)
	return out, err == nil
}

// holdsTrue reports whether after_unknown marks anything inside a value.
func holdsTrue(raw json.RawMessage) bool {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	for {
		token, err := decoder.Token()
		if err != nil {
			return false
		}
		if token == true {
			return true
		}
	}
}

// ReadDetails reads a plan for impact analysis. It refuses a plan that Terraform
// could not finish, because what is missing from it is unknown.
func ReadDetails(reader io.Reader) (Details, error) {
	var document struct {
		Errored  bool  `json:"errored"`
		Complete *bool `json:"complete"`
		// A plan without any resources has only the planned values.
		Planned *struct{} `json:"planned_values"`
		Changes []struct {
			Address  string  `json:"address"`
			Previous string  `json:"previous_address"`
			Type     string  `json:"type"`
			Change   changed `json:"change"`
		} `json:"resource_changes"`
	}
	if err := decode(reader, &document); err != nil {
		return Details{}, err
	}
	if document.Errored {
		return Details{}, fmt.Errorf("terraform stopped with an error while making this plan, so it is not whole")
	}
	if document.Changes == nil && document.Planned == nil {
		return Details{}, fmt.Errorf("this is not terraform show -json output of a plan")
	}
	result := Details{Partial: document.Complete != nil && !*document.Complete}
	changes := make([]Change, 0, len(document.Changes))
	for _, c := range document.Changes {
		change := Change{Address: c.Address, Type: c.Type}
		change.Change.Actions = c.Change.Actions
		changes = append(changes, change)
		result.Changes = append(result.Changes, Detail{Change: change, Attributes: c.Change.Attributes, Previous: c.Previous})
	}
	return result, validate(changes)
}
