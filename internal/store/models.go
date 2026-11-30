package store

import "time"

// User mirrors the original users table.
type User struct {
	ID        int64
	CreatedAt time.Time
	UpdatedAt time.Time
	Name      string
	Password  string
	Token     string
	Role      string
	IP        string
}

// Net mirrors the original nets table.
type Net struct {
	ID        int64
	CreatedAt time.Time
	UpdatedAt time.Time
	UserID    int64
	Name      string
	Password  string
	DHCP      string
	Broadcast bool
	Lease     uint
}

// Device mirrors the original devices table. SessionID is in-memory only.
type Device struct {
	ID        int64
	CreatedAt time.Time
	UpdatedAt time.Time
	NetID     int64
	VMac      string
	IP        string
	Online    bool
	OS        string
	Version   string
	Hostname  string
	Country   string
	Region    string
	RX        uint64
	TX        uint64
	SessionID string
}

// Route mirrors the original routes table.
type Route struct {
	ID        int64
	CreatedAt time.Time
	UpdatedAt time.Time
	NetID     int64
	DevAddr   string
	DevMask   string
	DstAddr   string
	DstMask   string
	NextHop   string
	Priority  int
}

// UserStats aggregates a user's networks, devices and traffic.
type UserStats struct {
	NetNum uint64
	DevNum uint64
	RX     uint64
	TX     uint64
}
