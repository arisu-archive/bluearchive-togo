from models import DisplayMode, EnumHolder

wire = {"Mode": "Active"}
model = EnumHolder.model_validate(wire)
assert model.mode is DisplayMode.Active, model
assert model.model_dump(by_alias=True, mode="json") == wire, model.model_dump(by_alias=True, mode="json")
