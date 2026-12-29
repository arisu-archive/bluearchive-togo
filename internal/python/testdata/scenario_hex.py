from models import HexHolder

wire = {"Location": "1, 2,3"}
model = HexHolder.model_validate(wire)
assert (model.location.x, model.location.y, model.location.z) == (1, 2, 3), model.location
assert model.model_dump(by_alias=True, mode="json") == {"Location": "1,2,3"}, model.model_dump(by_alias=True, mode="json")
