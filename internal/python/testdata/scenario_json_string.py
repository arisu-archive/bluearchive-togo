from models import json

wire = {"Payload": '{"Value":7}'}
model = json.model_validate(wire)
assert model.payload.value == 7, model.payload
assert model.model_dump(by_alias=True, mode="json") == wire, model.model_dump(by_alias=True, mode="json")
