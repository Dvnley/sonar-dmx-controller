package controller

// Holiday looks: ready-made show looks for the holidays, built the same way
// as the other show looks (the washes, the spider and the moving spots each
// get their own job). They are tagged with their holiday so the Show tab can
// put them in their own row, with the next holiday first.

func palette(name string) int {
	for i, p := range Palettes {
		if p.Name == name {
			return i
		}
	}
	return 0
}

var holidayLooks = []showLook{
	// Christmas: twinkling red, green and warm white on the washes, the
	// colors marching on the spider, the spots drifting like stars
	{"Christmas lights", "christmas", 90,
		lookPart{program: "twinkle", variation: palette("Christmas"), speed: 30, size: 100, level: 100},
		lookPart{program: "march", variation: palette("Christmas"), speed: 35, size: 100, level: 100},
		spotPart{"wander", 12, 45, 70, 0, -1}},
	{"Candy cane", "christmas", 100,
		lookPart{program: "march", variation: palette("Candy cane"), speed: 45, size: 100, level: 100},
		lookPart{program: "pulse", variation: palette("Candy cane"), speed: 45, level: 100},
		spotPart{"circle", 35, 60, 90, 0, -1}},
	{"Silent night", "christmas", 70,
		lookPart{program: "breathe", variation: palette("Winter"), speed: 12, level: 100},
		lookPart{program: "twinkle", variation: palette("Winter"), speed: 20, size: 100, level: 70, white: 60},
		spotPart{"wander", 8, 35, 45, 0, -1}},
	{"Festival of lights", "hanukkah", 85,
		lookPart{program: "fade", variation: palette("Hanukkah"), speed: 15, size: 100, level: 100},
		lookPart{program: "candle", speed: 30, level: 85},
		spotPart{"wander", 10, 35, 60, 0, -1}},
	{"New Year's Eve", "newyear", 100,
		lookPart{program: "fireworks", variation: palette("Gold & silver"), speed: 55, size: 100, level: 100},
		lookPart{program: "fireworks", variation: palette("Party"), speed: 60, size: 100, level: 100},
		spotPart{"sweep", 70, 100, 100, 0, 200}},
	{"Valentine's", "valentine", 85,
		lookPart{program: "heartbeat", variation: palette("Valentine"), speed: 30, level: 100},
		lookPart{program: "breathe", variation: palette("Valentine"), speed: 20, level: 90},
		spotPart{"nod", 20, 30, 70, 0, -1}},
	{"St Patrick's", "stpatrick", 100,
		lookPart{program: "march", variation: palette("Shamrock"), speed: 40, size: 100, level: 100},
		lookPart{program: "twinkle", variation: palette("Shamrock"), speed: 40, size: 100, level: 100},
		spotPart{"figure8", 40, 70, 90, 0, -1}},
	{"Fourth of July", "july4", 100,
		lookPart{program: "fireworks", variation: palette("Stars & stripes"), speed: 55, size: 100, level: 100},
		lookPart{program: "march", variation: palette("Stars & stripes"), speed: 50, size: 100, level: 100},
		spotPart{"sweep", 80, 100, 100, 0, 200}},
	{"Halloween", "halloween", 90,
		lookPart{program: "spooky", variation: palette("Halloween"), speed: 30, level: 100},
		lookPart{program: "spooky", variation: palette("Halloween"), speed: 25, level: 80, uv: 255},
		spotPart{"wander", 25, 60, 80, 0, -1}},
	{"Haunted house", "halloween", 80,
		lookPart{program: "lightning", speed: 45, level: 100},
		lookPart{rgb: [3]uint8{60, 0, 120}, level: 100, uv: 255},
		spotPart{"wander", 15, 70, 60, 0, -1}},
	{"Thanksgiving", "thanksgiving", 75,
		lookPart{program: "fade", variation: palette("Harvest"), speed: 12, size: 100, level: 100},
		lookPart{program: "candle", speed: 25, level: 90},
		spotPart{"", 0, 0, 0, -1, -1}},
}

// addHolidayLooksOnce adds the holiday looks to a saved config that has
// looks but has never had them, so they show up after an update without
// touching anything already saved. Must be called with mu held.
func (c *Controller) addHolidayLooksOnce() {
	if c.cfg.HolidayLooks {
		return
	}
	c.cfg.HolidayLooks = true
	if len(c.cfg.Moods) == 0 {
		return // "Add the ready-made looks" brings them with the rest
	}
	c.addLooks(holidayLooks)
	c.changed()
}
