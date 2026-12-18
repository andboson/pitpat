package osm

// dresel has one database per region, and no database of the world.
const dresel = "https://ovp.dresel.systems/"

// box is a rectangle of the map, in degrees.
type box struct{ south, west, north, east float64 }

func (b box) has(at cell) bool {
	lat, lon := float64(at.y)*at.deg(), float64(at.x)*at.deg()

	return lat >= b.south && lat < b.north && lon >= b.west && lon < b.east
}

// regionServers are the regional databases. Outside its data one answers with nothing rather than an error, which
// would be cached as an empty cell, so its boxes hold only what it surely has. Borders, coasts and islands the
// boxes leave out are asked of the global servers alone.
func regionServers() []Server {
	at := func(path string, boxes ...box) Server { return Server{URL: dresel + path, Only: boxes} }

	return []Server{
		at("api", // Europe
			box{37.5, -11, 71.5, 40},
			box{36, -10, 37.5, -1},    // southern Spain and Portugal
			box{36.6, 12, 37.5, 16},   // Sicily
			box{36, 20, 37.5, 35.5},   // southern Greece and Turkey
			box{34.5, 32, 35.8, 34.7}, // Cyprus
		),
		at("api-na",
			box{28, -168, 72, -52},  // the United States and Canada
			box{19, -117, 28, -90},  // Mexico
			box{24.4, -82, 28, -80}, // southern Florida
		),
		at("api-ca",
			box{10, -91.5, 15.5, -83}, // Guatemala to Costa Rica
			box{17.5, -85, 23.3, -65}, // the Greater Antilles
		),
		at("api-sa",
			box{-56, -81, 7, -34},
			box{7, -76, 12, -62}, // northern Colombia and Venezuela
		),
		at("api-as",
			box{8, 61, 55, 146},       // India to Japan
			box{-9, 95, 8, 130},       // south-east Asia
			box{29, 35, 37, 61},       // the Levant to Iran
			box{31.5, 34.5, 33.3, 35}, // the Israeli coast
			box{13, 44, 29, 61},       // eastern Arabia
			box{19, 39.5, 29, 44},     // western Arabia
		),
		at("api-af",
			box{-35, -18, 34, 32},
			box{-35, 32, 11, 51},
		),
		at("api-oc", box{-47.5, 112, -11, 180}),
	}
}
