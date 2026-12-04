package app

import (
	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
	instancesettings "github.com/Khaymah/dhow/apps/server/internal/Core/Settings"
	notifications "github.com/Khaymah/dhow/apps/server/internal/Modules/Notifications"
	secrets "github.com/Khaymah/dhow/apps/server/internal/Modules/Secrets"
	session "github.com/Khaymah/dhow/apps/server/internal/Modules/Session"
	sources "github.com/Khaymah/dhow/apps/server/internal/Modules/Sources"
	updates "github.com/Khaymah/dhow/apps/server/internal/Modules/Updates"
)

func ValueRegistry() (*keys.Registry, error) {
	var all []keys.Location
	all = append(all, session.ValueLocations()...)
	all = append(all, sources.ValueLocations()...)
	all = append(all, instancesettings.ValueLocations()...)
	all = append(all, secrets.ValueLocations()...)
	all = append(all, notifications.ValueLocations()...)
	all = append(all, updates.ValueLocations()...)
	return keys.NewRegistry(all...)
}
