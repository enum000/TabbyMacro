package main

import "strings"

// Квестодатели, их квесты и мобы. Списки квестов, порядок и поля взяты из Natro Macro (GPL-3.0).

type questGiver struct {
	id    string // так называется дорога: natro/paths/gtq-<id>.ahk
	title string // как написано в журнале
	rest  int    // через сколько минут после сдачи он даёт новый квест
}

// questGivers в том порядке, в каком выбирается поле.
var questGivers = []questGiver{
	{"polar", "Polar Bear", 0},
	{"black", "Black Bear", 60},
	{"bucko", "Bucko Bee", 0},
	{"riley", "Riley Bee", 0},
	{"brown", "Brown Bear", 60},
	{"honey", "Honey Bee", 0},
}

func questGiverOf(id string) (questGiver, bool) {
	for _, g := range questGivers {
		if g.id == id {
			return g, true
		}
	}
	return questGiver{}, false
}

// questLists — что просят в каждом квесте, по порядку строк. Поле или цвет пыльцы; «-моб»; «+место»; «=чем кормить»; any — делается
// само на любом поле. Нужно там, где по тексту задания не понять, куда идти, или строка не прочиталась.
var questLists = map[string]map[string]string{
	"polar": {
		"Aromatic Pie":         "Rose|Pine Tree|-Mantis|-Ladybugs",
		"Beetle Brew":          "Pineapple|Dandelion|-Ladybugs|-Rhino Beetles",
		"Candied Beetles":      "Strawberry|Blue Flower|-Rhino Beetles",
		"Exotic Salad":         "Cactus|Rose|Blue Flower|Clover",
		"Extreme Stir-Fry":     "Cactus|Bamboo|Dandelion|-Spider|-Scorpions|-Werewolf",
		"High Protein Bug Bar": "Sunflower|-Mantis|-Scorpions|-Spider",
		"Ladybug Poppers":      "Blue Flower|-Ladybugs",
		"Mantis Meatballs":     "Pine Tree|-Mantis",
		"Prickly Pears":        "Cactus",
		"Pumpkin Pie":          "Pumpkin|Sunflower|-Mantis",
		"Scorpion Salad":       "Rose|-Scorpions",
		"Spiced Kebab":         "Clover|Bamboo|-Werewolf",
		"Spider Pot-Pie":       "Mushroom|-Spider",
		"Spooky Stew":          "Spider|Mushroom|-Spider|-Werewolf",
		"Strawberry Skewers":   "Strawberry|Bamboo|-Scorpions",
		"Teriyaki Jerky":       "Pineapple|Spider|-Werewolf",
		"Thick Smoothie":       "Strawberry|Pumpkin",
		"Trail Mix":            "Sunflower|Pineapple",
		"Petal Tabbouleh":      "Pineapple|Strawberry|-Rhino Beetles",
		"Mashed Blooms":        "Pumpkin|Spider|Bamboo|-Spider",
	},
	"black": {
		"Just White":                 "white",
		"Just Red":                   "red",
		"Just Blue":                  "blue",
		"A Bit Of Both":              "red|blue",
		"Any Pollen":                 "any",
		"The Whole Lot":              "red|blue|white",
		"Between The Bamboo":         "blue|Bamboo",
		"Play In The Pumpkins":       "white|Pumpkin",
		"Plundering Pineapples":      "any|Pineapple",
		"Stroll In The Strawberries": "red|Strawberry",
		"Mid-Level Mission":          "Spider|Strawberry|Bamboo",
		"Blue Flower Bliss":          "Blue Flower",
		"Delve Into Dandelions":      "Dandelion",
		"Fun In The Sunflowers":      "Sunflower",
		"Mission For Mushrooms":      "Mushroom",
		"Leisurely Lowlands":         "Sunflower|Dandelion|Mushroom|Blue Flower",
		"Triple Trek":                "Mountain Top|Pepper|Coconut",
		"Pepper Patrol":              "Pepper",
	},
	"bucko": {
		"Abilities":  "any",
		"Bamboo":     "Bamboo",
		"Bombard":    "any|-Rhino Beetles|+ants|+ants",
		"Booster":    "any|+blue",
		"Clean-Up":   "Blue Flower|Bamboo|Pine Tree",
		"Extraction": "Clover|Cactus|Pumpkin",
		"Flowers":    "Blue Flower",
		"Goo":        "blue",
		"Medley":     "any|Bamboo|Pine Tree",
		"Picnic":     "Blue Flower|blue|=Blueberry|+ants|+ants",
		"Pine Trees": "Pine Tree",
		"Pollen":     "blue",
		"Scavenge":   "blue|any|blue",
		"Skirmish":   "Blue Flower|-Rhino Beetles",
		"Tango":      "blue|any|-Mantis",
		"Tour":       "Blue Flower|Bamboo|Pine Tree|-Rhino Beetles|-Mantis",
		"Petals":     "Pine Tree|Clover|Pineapple",
	},
	"riley": {
		"Abilities":    "any",
		"Booster":      "any|+red",
		"Clean-Up":     "Mushroom|Strawberry|Rose",
		"Extraction":   "Clover|Cactus|Pumpkin",
		"Goo":          "red",
		"Medley":       "any|Strawberry|Rose",
		"Mushrooms":    "Mushroom",
		"Picnic":       "Mushroom|Strawberry|=Strawberry|+ants",
		"Pollen":       "red",
		"Rampage":      "-All|-Ladybugs|+ants",
		"Roses":        "Rose",
		"Scavenge":     "red|any|Strawberry",
		"Skirmish":     "Mushroom|-Ladybugs",
		"Strawberries": "Strawberry",
		"Tango":        "red|any|-Scorpions",
		"Tour":         "Mushroom|Strawberry|Rose|-Ladybugs|-Scorpions",
		"Petals":       "Strawberry|Clover|Spider",
	},
}

// questPlan превращает строку из questLists в задания.
func questPlan(list string) (out []QuestTask) {
	if list == "" {
		return nil
	}
	for _, s := range strings.Split(list, "|") {
		switch t := s[1:]; {
		case s == "any":
			out = append(out, QuestTask{Do: "any"})
		case s[0] == '-':
			out = append(out, QuestTask{Do: "kill", What: t})
		case s[0] == '+' && t == "ants":
			out = append(out, QuestTask{Do: "ants"})
		case s[0] == '+':
			out = append(out, QuestTask{Do: "boost", What: t})
		case s[0] == '=':
			out = append(out, QuestTask{Do: "feed", What: t})
		default:
			out = append(out, QuestTask{Do: "gather", What: s})
		}
	}
	return
}

// questFieldText — как поле называется в задании.
var questFieldText = map[string]string{
	"Sunflower": "Sunflower Field", "Dandelion": "Dandelion Field", "Mushroom": "Mushroom Field", "Blue Flower": "Blue Flower Field",
	"Clover": "Clover Field", "Spider": "Spider Field", "Strawberry": "Strawberry Field", "Bamboo": "Bamboo Field",
	"Pineapple": "Pineapple Patch", "Stump": "Stump Field", "Cactus": "Cactus Field", "Pumpkin": "Pumpkin Patch",
	"Pine Tree": "Pine Tree Forest", "Rose": "Rose Field", "Mountain Top": "Mountain Top Field", "Coconut": "Coconut Field", "Pepper": "Pepper Patch",
}

// questColors — где собирать пыльцу цвета, если поле не названо: сколько пчёл нужно и куда тогда идти.
var questColors = map[string][]struct {
	bees  int
	field string
}{
	"red":   {{35, "Pepper"}, {15, "Rose"}, {5, "Strawberry"}, {0, "Mushroom"}},
	"blue":  {{15, "Pine Tree"}, {5, "Bamboo"}, {0, "Blue Flower"}},
	"white": {{10, "Pineapple"}, {5, "Spider"}, {0, "Sunflower"}},
}

func questColorField(color string, bees int) string {
	for _, c := range questColors[color] {
		if bees >= c.bees {
			return c.field
		}
	}
	return ""
}

type questMob struct {
	name, word string // word — как в задании
	again      int    // через сколько секунд появляется снова
	fields     []string
}

var questMobs = []questMob{
	{"Rhino Beetles", "rhino beetle", 330, []string{"Blue Flower", "Bamboo", "Clover", "Pineapple"}},
	{"Ladybugs", "ladybug", 330, []string{"Strawberry", "Mushroom", "Clover"}},
	{"Scorpions", "scorpion", 1230, []string{"Rose"}},
	{"Mantis", "mantis", 1230, []string{"Pine Tree", "Pineapple"}},
	{"Spider", "spider", 1830, []string{"Spider"}},
	{"Werewolf", "werewol", 3630, []string{"Pumpkin"}},
}

// questGate — сколько пчёл нужно, чтобы попасть на поле.
var questGate = map[string]int{"Bamboo": 5, "Spider": 5, "Strawberry": 5, "Pineapple": 10, "Stump": 10, "Cactus": 15, "Pumpkin": 15, "Pine Tree": 15, "Rose": 15, "Mountain Top": 25, "Coconut": 35, "Pepper": 35}
