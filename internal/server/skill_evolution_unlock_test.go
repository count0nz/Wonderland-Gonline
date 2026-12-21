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
