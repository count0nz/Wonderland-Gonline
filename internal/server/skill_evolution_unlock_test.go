package server

import (
	"testing"
	"wonderland-gonline/internal/assets"
	"wonderland-gonline/internal/game"
)

// Flame Attack caps at grade 5 while its stored evolution requires grade 10;
// a maxed prerequisite must still unlock Flame Hit.
func TestSkillEvolutionUnlocksWhenPrerequisiteCappedBelowRequiredGrade(t *testing.T) {
	s := &Server{Assets: &assets.Catalog{
		Skills: map[uint16]assets.Skill{
			11016: {ID: 11016, MaximumGrade: assets.GradeLimit(5)},
			11029: {ID: 11029, MaximumGrade: assets.GradeLimit(10)},
		},
		SkillEvolutions: []assets.SkillEvolution{
			{FromSkill: 11016, ToSkill: 11029, RequiredGrade: 10},
		},
	}}
	c := &game.Character{Skills: []game.LearnedSkill{{ID: 11016, Grade: 4}}}
	s.unlockQualifiedSkills(c, true)
	for _, sk := range c.Skills {
		if sk.ID == 11029 {
			t.Fatal("unlocked below prerequisite cap")
		}
	}
	c.Skills[0].Grade = 5
	s.unlockQualifiedSkills(c, true)
	found := false
	for _, sk := range c.Skills {
		if sk.ID == 11029 {
			found = true
		}
	}
	if !found {
		t.Fatalf("maxed Flame Attack did not unlock Flame Hit: %+v", c.Skills)
	}
}

// Every first-tier family caps at grade 5 while its stored evolution
// requires grade 10; maxing the first tier unlocks the second, and maxing
// the second (grade 10) unlocks the third. Login runs this same check, so
// existing characters unlock retroactively without re-levelling.
func TestSkillEvolutionFamiliesUnlockAtEachTierCap(t *testing.T) {
	families := []struct{ first, second, third uint16 }{
		{11016, 11029, 11025}, // Flame Attack -> Flame Hit -> Flame Beating
		{15102, 15015, 15103}, // Five Star Attack -> Five Star Hit -> Five Star Beating
		{15044, 15017, 15045}, // Hagendis Attack -> Hagendis Hit -> Hagendis Beating
	}
	skills := map[uint16]assets.Skill{}
	var evolutions []assets.SkillEvolution
	for _, f := range families {
		skills[f.first] = assets.Skill{ID: f.first, MaximumGrade: assets.GradeLimit(5)}
		skills[f.second] = assets.Skill{ID: f.second, MaximumGrade: assets.GradeLimit(10)}
		skills[f.third] = assets.Skill{ID: f.third, MaximumGrade: assets.GradeLimit(15)}
		evolutions = append(evolutions,
			assets.SkillEvolution{FromSkill: f.first, ToSkill: f.second, RequiredGrade: 10},
			assets.SkillEvolution{FromSkill: f.second, ToSkill: f.third, RequiredGrade: 10})
	}
	s := &Server{Assets: &assets.Catalog{Skills: skills, SkillEvolutions: evolutions}}
	c := &game.Character{}
	for _, f := range families {
		c.Skills = append(c.Skills, game.LearnedSkill{ID: f.first, Grade: 5})
	}
	s.unlockQualifiedSkills(c, true)
	grade := func(id uint16) byte {
		for _, sk := range c.Skills {
			if sk.ID == id {
				return sk.Grade
			}
		}
		return 0
	}
	for _, f := range families {
		if grade(f.second) != 1 || grade(f.third) != 0 {
			t.Fatalf("family %d: second tier grade %d, third tier grade %d", f.first, grade(f.second), grade(f.third))
		}
	}
	for i := range c.Skills {
		for _, f := range families {
			if c.Skills[i].ID == f.second {
				c.Skills[i].Grade = 10
			}
		}
	}
	s.unlockQualifiedSkills(c, true)
	for _, f := range families {
		if grade(f.third) != 1 {
			t.Fatalf("family %d: third tier grade %d after maxing second", f.first, grade(f.third))
		}
	}
}
