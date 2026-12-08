package model

import (
	"fmt"
	"strings"
)

// ValidateDescriptions checks that all required model descriptions are present.
func (i *Input) ValidateDescriptions() error {
	var missing []string
	check := func(path, description string) {
		if strings.TrimSpace(description) == "" {
			missing = append(missing, path+"/description")
		}
	}
	for _, id := range keys(i.Systems) {
		system := i.Systems[id]
		path := pointer("/systems", id)
		for _, moduleID := range keys(system.Modules) {
			module := system.Modules[moduleID]
			types := pointer(path+"/modules", moduleID) + "/types"
			for _, name := range keys(module.Types) {
				parent := pointer(types, name)
				check(parent, module.Types[name].Description)
				for _, field := range keys(module.Types[name].Fields) {
					check(pointer(parent+"/fields", field), module.Types[name].Fields[field].Description)
				}
			}
		}
		for _, storeID := range keys(system.Stores) {
			store := system.Stores[storeID]
			tables := pointer(path+"/stores", storeID) + "/tables"
			for _, name := range keys(store.Tables) {
				parent := pointer(tables, name)
				check(parent, store.Tables[name].Description)
				for _, column := range keys(store.Tables[name].Columns) {
					check(pointer(parent+"/columns", column), store.Tables[name].Columns[column].Description)
				}
			}
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%d missing or blank descriptions:\n  %s", len(missing), strings.Join(missing, "\n  "))
	}
	return nil
}
