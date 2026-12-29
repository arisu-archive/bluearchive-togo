from models import VectorHolder

wire = {"Position2": [1, 2], "Position3": [3, 4, 5], "Position4": [6, 7, 8, 9]}
model = VectorHolder.model_validate(wire)
assert (model.position2.x, model.position2.y) == (1, 2), model.position2
assert (model.position3.x, model.position3.y, model.position3.z) == (3, 4, 5), model.position3
assert (model.position4.x, model.position4.y, model.position4.z, model.position4.w) == (6, 7, 8, 9), model.position4
assert model.model_dump(by_alias=True, mode="json") == wire, model.model_dump(by_alias=True, mode="json")
