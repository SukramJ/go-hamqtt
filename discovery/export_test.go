// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.

package discovery

import (
	"reflect"

	hacatalog "sukramj.dev/go-ha-catalog"
)

// NonNumericSensorClasses exposes the derived non-numeric set to the
// external tests, which pin it against Home Assistant's own constant.
var NonNumericSensorClasses = nonNumericSensorClasses

// CatalogCopyIsPristine reports whether the catalog copy the package decoded
// once (loadCatalog) still equals a fresh decode, i.e. whether anything in
// the package has written to the shared tables.
func CatalogCopyIsPristine() (bool, error) {
	shared, err := loadCatalog()
	if err != nil {
		return false, err
	}
	var fresh catalogTables
	if fresh.mqtt, err = hacatalog.LoadMQTT(); err != nil {
		return false, err
	}
	if fresh.relations, err = hacatalog.LoadRelations(); err != nil {
		return false, err
	}
	if fresh.deviceClasses, err = hacatalog.LoadDeviceClasses(); err != nil {
		return false, err
	}
	if fresh.sensor, err = hacatalog.LoadSensor(); err != nil {
		return false, err
	}
	return reflect.DeepEqual(shared, fresh), nil
}
