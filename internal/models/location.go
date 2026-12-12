package models

import "time"

type Location struct {
	ID             string    `json:"id" firestore:"id"`
	UID            string    `json:"uid" firestore:"uid"`
	EmployeeID     string    `json:"employeeId" firestore:"employeeId"`
	Name           string    `json:"name" firestore:"name"`
	Lat            float64   `json:"lat" firestore:"lat"`
	Log            float64   `json:"log" firestore:"log"`
	AccuracyMeters float64   `json:"accuracyMeters" firestore:"accuracyMeters"`
	BatteryStatus  int       `json:"batteryStatus" firestore:"batteryStatus"`
	IsOnShift      bool      `json:"isOnShift" firestore:"isOnShift"`
	GeneratedAt    time.Time `json:"generatedAt" firestore:"generatedAt"`
	CreatedAt      time.Time `json:"createdAt,omitempty" firestore:"createdAt,omitempty"`
}
