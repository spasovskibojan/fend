"""Fend's sidecar: a local HTTP service around the model.

Texts are untrusted and private, so nothing about them is ever logged.
"""

from fastapi import FastAPI, HTTPException
from pydantic import BaseModel, Field

from model import NAME, REVISION, Model, TextTooLong
from power import run_at_full_speed

MAX_CHARACTERS = 1_000_000

run_at_full_speed()
app = FastAPI(docs_url=None, redoc_url=None, openapi_url=None)
model = Model()


class Request(BaseModel):
    text: str = Field(max_length=MAX_CHARACTERS)


class Response(BaseModel):
    model: str
    score: float
    start: int
    end: int


@app.post("/classify")
def classify(request: Request) -> Response:
    try:
        opinion = model.judge(request.text)
    except TextTooLong as error:
        raise HTTPException(413, str(error)) from None
    return Response(
        model=f"{NAME}@{REVISION[:8]}", score=opinion.score, start=opinion.start, end=opinion.end
    )
