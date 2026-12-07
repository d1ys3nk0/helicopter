package model

import (
	"fmt"
	"strings"
)

func (i *Input) validateDescriptions() error {
	var missing []string
	check := func(path, description string) {
		if strings.TrimSpace(description) == "" {
			missing = append(missing, path+"/description")
		}
	}
	for _, id := range keys(i.Systems) {
		system, annotations := i.Systems[id], i.Annotations.Systems[id]
		path := pointer("/systems", id)
		for _, moduleID := range keys(system.Modules) {
			module := system.Modules[moduleID]
			prose := annotations.Modules[moduleID]
			types := pointer(path+"/modules", moduleID) + "/types"
			for _, name := range keys(module.Types) {
				parent := pointer(types, name)
				check(parent, prose.Types[name].Description)
				for _, field := range keys(module.Types[name].Fields) {
					check(pointer(parent+"/fields", field), prose.Types[name].Fields[field].Description)
				}
			}
		}
		for _, storeID := range keys(system.Stores) {
			store := system.Stores[storeID]
			prose := annotations.Stores[storeID]
			tables := pointer(path+"/stores", storeID) + "/tables"
			for _, name := range keys(store.Tables) {
				parent := pointer(tables, name)
				check(parent, prose.Tables[name].Description)
				for _, column := range keys(store.Tables[name].Columns) {
					check(pointer(parent+"/columns", column), prose.Tables[name].Columns[column].Description)
				}
			}
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%d missing or blank descriptions:\n  %s", len(missing), strings.Join(missing, "\n  "))
	}
	return nil
}

func (i *Input) validateAnnotations() error {
	for _, id := range keys(i.Annotations.Systems) {
		p := pointer("/systems", id)
		s, exists := i.Systems[id]
		if !exists {
			return invalid(p, "unknown system %q", id)
		}
		a := i.Annotations.Systems[id]
		if err := validateModuleAnnotations(p+"/modules", a.Modules, s.Modules); err != nil {
			return err
		}
		if err := validateStoreAnnotations(p+"/stores", a.Stores, s.Stores); err != nil {
			return err
		}
		if err := annotatedKeys(p+"/relations", a.Relations, s.Relations, "relation"); err != nil {
			return err
		}
		if err := annotatedKeys(p+"/operations", a.Operations, s.Operations, "operation"); err != nil {
			return err
		}
	}
	return nil
}

func validateModuleAnnotations(path string, annotations map[string]ModuleAnnotations, facts map[string]Module) error {
	for _, id := range keys(annotations) {
		p := pointer(path, id)
		m, exists := facts[id]
		if !exists {
			return invalid(p, "unknown module %q", id)
		}
		for _, typeID := range keys(annotations[id].Types) {
			child := pointer(p+"/types", typeID)
			t, exists := m.Types[typeID]
			if !exists {
				return invalid(child, "unknown type %q", typeID)
			}
			if err := annotatedKeys(child+"/fields", annotations[id].Types[typeID].Fields, t.Fields, "field"); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateStoreAnnotations(path string, annotations map[string]StoreAnnotations, facts map[string]Store) error {
	for _, id := range keys(annotations) {
		p := pointer(path, id)
		s, exists := facts[id]
		if !exists {
			return invalid(p, "unknown store %q", id)
		}
		for _, tableID := range keys(annotations[id].Tables) {
			child := pointer(p+"/tables", tableID)
			t, exists := s.Tables[tableID]
			if !exists {
				return invalid(child, "unknown table %q", tableID)
			}
			a := annotations[id].Tables[tableID]
			if err := annotatedKeys(child+"/columns", a.Columns, t.Columns, "column"); err != nil {
				return err
			}
			if err := annotatedKeys(child+"/foreign_keys", a.ForeignKeys, t.ForeignKeys, "foreign key"); err != nil {
				return err
			}
		}
	}
	return nil
}

func annotatedKeys[T any](p string, prose map[string]Prose, facts map[string]T, noun string) error {
	for _, id := range keys(prose) {
		if err := require(facts, pointer(p, id), id, noun); err != nil {
			return err
		}
	}
	return nil
}
