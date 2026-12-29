package main

// Fake Kolkata restaurants for local development and demos. Names are invented.

type seedItem struct {
	Name, Desc string
	Rupees     int64
	Veg        bool
}

type seedCategory struct {
	Name  string
	Items []seedItem
}

type seedRestaurant struct {
	Slug, Name, Desc, Address, Area string
	Cuisines                        []string
	Lat, Lng                        float64
	CostForTwoRupees                int64
	Rating                          float64
	RatingCount                     int32
	PrepMinutes                     int32
	PureVeg                         bool
	Menu                            []seedCategory
}

var bengaliMenu = []seedCategory{
	{"Starters", []seedItem{
		{"Fish Fry", "Bhetki fillet, crumb-fried, kasundi on the side", 180, false},
		{"Vegetable Chop", "Beetroot and peanut croquette", 60, true},
		{"Mochar Chop", "Banana flower croquette", 80, true},
	}},
	{"Mains", []seedItem{
		{"Kosha Mangsho", "Slow-cooked spicy mutton", 380, false},
		{"Chingri Malai Curry", "Prawns in coconut milk gravy", 420, false},
		{"Shorshe Ilish", "Hilsa in mustard sauce (seasonal)", 520, false},
		{"Dhokar Dalna", "Lentil cakes in gravy", 190, true},
		{"Shukto", "Mixed vegetables with bitter gourd", 160, true},
	}},
	{"Rice and Breads", []seedItem{
		{"Basanti Pulao", "Sweet saffron pulao", 170, true},
		{"Steamed Rice", "", 70, true},
		{"Luchi (4 pcs)", "Deep-fried flatbread", 80, true},
	}},
	{"Desserts", []seedItem{
		{"Mishti Doi", "Sweet caramelised yoghurt", 70, true},
		{"Rosogolla (2 pcs)", "", 50, true},
	}},
}

var biryaniMenu = []seedCategory{
	{"Biryani", []seedItem{
		{"Kolkata Mutton Biryani", "With potato and egg", 340, false},
		{"Kolkata Chicken Biryani", "With potato and egg", 280, false},
		{"Veg Biryani", "", 220, true},
	}},
	{"Kebabs", []seedItem{
		{"Chicken Reshmi Kebab", "6 pcs", 260, false},
		{"Mutton Galouti Kebab", "4 pcs", 320, false},
		{"Paneer Tikka", "6 pcs", 240, true},
	}},
	{"Curries", []seedItem{
		{"Mutton Chaap", "Slow-cooked rib chops", 300, false},
		{"Chicken Rezala", "White gravy with yoghurt and poppy", 290, false},
	}},
	{"Desserts", []seedItem{
		{"Firni", "Ground rice pudding", 90, true},
	}},
}

var chineseMenu = []seedCategory{
	{"Soups", []seedItem{
		{"Hot and Sour Soup (Veg)", "", 140, true},
		{"Manchow Soup (Chicken)", "", 170, false},
	}},
	{"Starters", []seedItem{
		{"Chilli Chicken (Dry)", "Tangra style", 260, false},
		{"Golden Fried Prawns", "", 340, false},
		{"Chilli Paneer", "", 230, true},
	}},
	{"Mains", []seedItem{
		{"Mixed Hakka Noodles", "Chicken, egg and prawn", 250, false},
		{"Veg Fried Rice", "", 180, true},
		{"Chilli Garlic Noodles (Veg)", "", 190, true},
		{"Fish in Hot Garlic Sauce", "", 320, false},
	}},
}

var streetMenu = []seedCategory{
	{"Rolls", []seedItem{
		{"Egg Roll", "", 60, false},
		{"Chicken Kathi Roll", "", 110, false},
		{"Double Egg Chicken Roll", "", 140, false},
		{"Paneer Roll", "", 100, true},
	}},
	{"Snacks", []seedItem{
		{"Phuchka (6 pcs)", "", 50, true},
		{"Jhalmuri", "", 40, true},
		{"Ghugni Chaat", "", 60, true},
	}},
	{"Drinks", []seedItem{
		{"Lassi", "", 70, true},
		{"Lebu Cha", "Lemon tea", 20, true},
	}},
}

var vegMenu = []seedCategory{
	{"Thalis", []seedItem{
		{"Bengali Veg Thali", "Rice, dal, two sabzi, chutney, papad, dessert", 260, true},
		{"North Indian Thali", "Rotis, dal makhani, paneer, rice, raita", 290, true},
	}},
	{"Mains", []seedItem{
		{"Paneer Butter Masala", "", 240, true},
		{"Dal Makhani", "", 200, true},
		{"Aloo Posto", "Potatoes in poppy seed paste", 150, true},
	}},
	{"Breads", []seedItem{
		{"Butter Naan", "", 50, true},
		{"Tandoori Roti", "", 30, true},
	}},
}

var cafeMenu = []seedCategory{
	{"Coffee", []seedItem{
		{"Cappuccino", "", 160, true},
		{"Cold Coffee", "", 180, true},
	}},
	{"Bakes", []seedItem{
		{"Chocolate Brownie", "", 120, true},
		{"Chicken Puff", "", 80, false},
	}},
	{"Sandwiches", []seedItem{
		{"Grilled Chicken Sandwich", "", 220, false},
		{"Veg Club Sandwich", "", 190, true},
	}},
}

var restaurants = []seedRestaurant{
	{"park-street-thakurbari", "Thakurbari Kitchen", "Home-style Bengali cooking", "18 Park Street", "Park Street",
		[]string{"bengali", "seafood"}, 22.5535, 88.3520, 900, 4.4, 2310, 25, false, bengaliMenu},
	{"esplanade-nawabi-handi", "Nawabi Handi", "Kolkata biryani and Awadhi kebabs", "7 Chowringhee Lane", "Esplanade",
		[]string{"biryani", "mughlai"}, 22.5646, 88.3510, 700, 4.2, 5120, 20, false, biryaniMenu},
	{"tangra-red-lantern", "Red Lantern Tangra", "Indo-Chinese, Tangra style", "41 Matheswartala Road", "Tangra",
		[]string{"chinese"}, 22.5500, 88.3910, 800, 4.3, 3890, 22, false, chineseMenu},
	{"gariahat-roll-corner", "Gariahat Roll Corner", "Kathi rolls and street snacks", "102 Rashbehari Avenue", "Gariahat",
		[]string{"rolls", "street food"}, 22.5180, 88.3670, 250, 4.1, 8410, 12, false, streetMenu},
	{"sector-v-byte-cafe", "Byte Cafe", "Coffee and quick bites for Sector V", "Block EP, Sector V", "Salt Lake Sector V",
		[]string{"cafe", "continental"}, 22.5726, 88.4319, 500, 4.0, 1260, 10, false, cafeMenu},
	{"new-town-annapurna", "Annapurna Bhojanalaya", "Pure veg thalis", "Action Area I, New Town", "New Town",
		[]string{"north indian", "bengali", "thali"}, 22.5806, 88.4620, 450, 4.3, 2040, 18, true, vegMenu},
	{"ballygunge-ilish-ghar", "Ilish Ghar", "Fish curries from both Bengals", "22 Gurusaday Road", "Ballygunge",
		[]string{"bengali", "seafood"}, 22.5260, 88.3650, 1100, 4.5, 1780, 28, false, bengaliMenu},
	{"college-street-mitra-cabin", "Mitra Cabin", "Old-school cabin snacks and rolls", "College Street", "College Street",
		[]string{"rolls", "street food"}, 22.5760, 88.3630, 300, 4.2, 3320, 15, false, streetMenu},
	{"behala-biryani-bari", "Biryani Bari", "Big-pot Kolkata biryani", "Diamond Harbour Road", "Behala",
		[]string{"biryani"}, 22.4980, 88.3110, 600, 3.9, 4470, 20, false, biryaniMenu},
	{"dum-dum-dragon-wok", "Dragon Wok", "Chinese takeaway", "Nagerbazar", "Dum Dum",
		[]string{"chinese"}, 22.6230, 88.4180, 550, 3.8, 960, 18, false, chineseMenu},
	{"kasba-green-leaf", "Green Leaf", "Vegetarian North Indian and Bengali", "Rajdanga Main Road", "Kasba",
		[]string{"north indian", "thali"}, 22.5150, 88.3900, 400, 4.1, 1150, 16, true, vegMenu},
	{"tollygunge-adda-cafe", "Adda Cafe", "Coffee, bakes and long conversations", "Tollygunge Circular Road", "Tollygunge",
		[]string{"cafe"}, 22.4980, 88.3460, 450, 4.2, 870, 10, false, cafeMenu},
}

// launchZone covers every seed restaurant: central and south Kolkata, Salt Lake,
// New Town and Dum Dum. Created only when no zone exists yet.
var launchZone = [][2]float64{{88.29, 22.48}, {88.48, 22.48}, {88.48, 22.64}, {88.29, 22.64}}

// seedHours are opening hours by slug ("HH:MM-HH:MM", every day). A slug that
// isn't listed is open all day: Thakurbari Kitchen stays open so the demo and
// the end-to-end test work at any hour.
var seedHours = map[string][]string{
	"esplanade-nawabi-handi":     {"12:00-16:00", "19:00-23:30"},
	"tangra-red-lantern":         {"12:00-15:30", "18:30-23:00"},
	"gariahat-roll-corner":       {"16:00-01:00"},
	"sector-v-byte-cafe":         {"08:00-20:00"},
	"new-town-annapurna":         {"11:00-22:30"},
	"ballygunge-ilish-ghar":      {"12:00-15:30", "19:00-22:30"},
	"college-street-mitra-cabin": {"10:00-21:00"},
	"behala-biryani-bari":        {"11:30-23:59"},
	"dum-dum-dragon-wok":         {"12:00-23:00"},
	"kasba-green-leaf":           {"07:30-22:00"},
	"tollygunge-adda-cafe":       {"09:00-23:00"},
}

// Sizes, add-ons, food marks and serving times for a few seed dishes, so the
// demo shows the customise sheet. Keyed by restaurant slug, then dish name.
type seedAddon struct {
	Name   string
	Rupees int64
	Veg    bool
}

type seedGroup struct {
	Name     string
	Min, Max int
	Addons   []seedAddon
}

type seedSize struct {
	Name   string
	Rupees int64
}

type seedExtra struct {
	Egg       bool
	Spice     int
	Allergens []string
	Sizes     []seedSize
	Groups    []seedGroup
}

var biryaniExtras = seedExtra{
	Egg: true, Spice: 1,
	Sizes: []seedSize{{"Half", 0}, {"Full", 0}}, // prices filled from the dish price
	Groups: []seedGroup{{"Extras", 0, 3, []seedAddon{
		{"Extra aloo", 20, true}, {"Extra egg", 25, false}, {"Raita", 40, true},
	}}},
}

// seedHealth is per serving, for a first look at the diet filters (#39). Example numbers, not lab results.
type seedHealth struct {
	Calories, Protein int
	Tags              []string
}

var seedHealths = map[string]seedHealth{
	"Fish Fry":                    {320, 22, nil},
	"Vegetable Chop":              {210, 4, []string{"vegan"}},
	"Mochar Chop":                 {190, 5, []string{"vegan"}},
	"Kosha Mangsho":               {480, 34, nil},
	"Chingri Malai Curry":         {430, 24, nil},
	"Shorshe Ilish":               {410, 28, nil},
	"Dhokar Dalna":                {340, 14, []string{"no_onion_garlic"}},
	"Shukto":                      {180, 5, []string{"no_onion_garlic", "low_oil"}},
	"Basanti Pulao":               {390, 6, []string{"jain"}},
	"Steamed Rice":                {260, 5, []string{"vegan", "jain", "low_oil"}},
	"Luchi (4 pcs)":               {360, 6, []string{"vegan", "jain"}},
	"Mishti Doi":                  {220, 6, []string{"jain"}},
	"Kolkata Mutton Biryani":      {720, 32, nil},
	"Kolkata Chicken Biryani":     {650, 30, nil},
	"Chicken Reshmi Kebab":        {380, 36, []string{"low_oil"}},
	"Paneer Tikka":                {350, 21, []string{"low_oil"}},
	"Hot and Sour Soup (Veg)":     {110, 4, []string{"vegan", "low_oil"}},
	"Chilli Garlic Noodles (Veg)": {460, 10, []string{"vegan"}},
	"Jhalmuri":                    {180, 5, []string{"vegan"}},
	"Lebu Cha":                    {30, 0, []string{"vegan", "low_oil"}},
	"Bengali Veg Thali":           {680, 18, []string{"no_onion_garlic"}},
	"Tandoori Roti":               {120, 4, []string{"vegan", "jain", "low_oil"}},
	"Aloo Posto":                  {290, 6, []string{"vegan", "no_onion_garlic"}},
	"Grilled Chicken Sandwich":    {420, 28, []string{"low_oil"}},
}

var seedExtras = map[string]map[string]seedExtra{
	"park-street-thakurbari": {
		"Fish Fry":            {Allergens: []string{"fish", "gluten", "mustard"}, Spice: 1},
		"Kosha Mangsho":       {Spice: 3, Sizes: []seedSize{{"Half (2 pcs)", 220}, {"Full (4 pcs)", 380}}, Groups: []seedGroup{{"Add a side", 0, 2, []seedAddon{{"Luchi (4 pcs)", 60, true}, {"Basanti Pulao (half)", 90, true}}}}},
		"Chingri Malai Curry": {Allergens: []string{"shellfish", "dairy"}},
		"Shorshe Ilish":       {Allergens: []string{"fish", "mustard"}, Spice: 2},
		"Mishti Doi":          {Allergens: []string{"dairy"}},
		"Rosogolla (2 pcs)":   {Allergens: []string{"dairy"}},
	},
	"esplanade-nawabi-handi": {
		"Kolkata Mutton Biryani":  biryaniExtras,
		"Kolkata Chicken Biryani": biryaniExtras,
	},
	"gariahat-roll-corner": {
		"Egg Roll": {Egg: true, Spice: 1, Groups: []seedGroup{{"Make it", 1, 1, []seedAddon{{"Single egg", 0, false}, {"Double egg", 20, false}}}}},
	},
}

// seedServes limits whole sections to a time of day (Kolkata time).
var seedServes = map[string]map[string][2]string{
	"sector-v-byte-cafe": {"Bakes": {"08:00", "12:00"}},
}
