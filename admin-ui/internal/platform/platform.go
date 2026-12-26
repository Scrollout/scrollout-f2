// Package platform gives a service its configuration, JSON log, trace context, health port and orderly stop.
//
// Each service has its own copy, because no service imports code of another one.
package platform
