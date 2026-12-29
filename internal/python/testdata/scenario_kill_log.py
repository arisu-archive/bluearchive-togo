from models import KillLogCollection

wire = {"7": 12, "9": 14}
model = KillLogCollection.model_validate(wire)
assert [(item.entity_id.unique_id, item.frame) for item in model.root] == [(7, 12), (9, 14)], model.root
assert model.model_dump(by_alias=True, mode="json") == wire, model.model_dump(by_alias=True, mode="json")
