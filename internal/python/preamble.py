from enum import IntEnum, StrEnum
from typing import Any

from pydantic import BaseModel, ConfigDict, Field, RootModel, field_serializer, field_validator, model_serializer, model_validator


class _ArchiveModel(BaseModel):
    model_config = ConfigDict(populate_by_name=True)

    @model_serializer(mode="wrap")
    def _archive_serialize(self, handler):
        data = handler(self)
        for name, field in type(self).model_fields.items():
            extra = field.json_schema_extra or {}
            value = getattr(self, name)
            omit_none = extra.get("ba_omit_none", False) and value is None
            omit_default = (
                extra.get("ba_omit_default", False)
                and not field.is_required()
                and value == field.default
            )
            if omit_none or omit_default:
                data.pop(name, None)
                if field.alias:
                    data.pop(field.alias, None)
        return data


class Vector2(_ArchiveModel):
    x: float = Field(alias="X")
    y: float = Field(alias="Y")


class Vector3(_ArchiveModel):
    x: float = Field(alias="X")
    y: float = Field(alias="Y")
    z: float = Field(alias="Z")


class Vector4(_ArchiveModel):
    x: float = Field(alias="X")
    y: float = Field(alias="Y")
    z: float = Field(alias="Z")
    w: float = Field(alias="W")


class Quaternion(Vector4):
    pass


class Color(_ArchiveModel):
    r: float = Field(alias="R")
    g: float = Field(alias="G")
    b: float = Field(alias="B")
    a: float = Field(alias="A")
