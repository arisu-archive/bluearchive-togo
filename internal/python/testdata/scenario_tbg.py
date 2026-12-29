from models import (
    TBGBattleEncounterDB,
    TBGFacilityEncounterDB,
    TBGHolder,
    TBGRandomEncounterDB,
    TBGTreasureBoxEncounterDB,
)

cases = [
    (1, TBGBattleEncounterDB, "battle_id"),
    (2, TBGBattleEncounterDB, "battle_id"),
    (3, TBGRandomEncounterDB, "random_id"),
    (4, TBGFacilityEncounterDB, "facility_id"),
    (5, TBGTreasureBoxEncounterDB, "treasure_id"),
]
for discriminator, expected_type, identifier_name in cases:
    payload = {"type": discriminator, identifier_name: 100 + discriminator}
    wire = {"Encounter": payload}
    model = TBGHolder.model_validate(wire)
    assert isinstance(model.encounter.root, expected_type), model.encounter.root
    assert model.model_dump(by_alias=True, mode="json") == wire, model.model_dump(by_alias=True, mode="json")
