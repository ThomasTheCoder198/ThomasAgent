import { describe, expect, it } from "vitest";
import { emptyModelFields, modelInput, validateModel } from "./model-form";

describe("manual model form", () => {
  it("requires a model ref and capabilities and leaves unknown metadata absent", () => {
    expect(validateModel({ ...emptyModelFields(), capabilities: [] })).toEqual({
      modelRef: "required",
      capabilities: "required",
    });
    expect(modelInput("p1", { ...emptyModelFields(), modelRef: " custom/model " })).toEqual({
      providerId: "p1",
      modelRef: "custom/model",
      displayName: "custom/model",
      capabilities: ["chat"],
    });
  });
  it.each(["-1", "0", "1.5", "Infinity", "NaN", "9007199254740992"])(
    "rejects invalid context %s",
    (contextWindow) => {
      expect(validateModel({ ...emptyModelFields(), modelRef: "model", contextWindow })).toEqual({
        contextWindow: "invalid",
      });
    },
  );
  it.each(["-0.1", "Infinity", "NaN"])("rejects invalid price %s", (inputPricePerMTok) => {
    expect(validateModel({ ...emptyModelFields(), modelRef: "model", inputPricePerMTok })).toEqual({
      inputPricePerMTok: "invalid",
    });
  });
  it("keeps zero prices distinct from unknown prices and converts known metadata", () => {
    const fields = {
      ...emptyModelFields(),
      modelRef: "model",
      contextWindow: "128000",
      inputPricePerMTok: "0",
      outputPricePerMTok: "0.5",
    };
    expect(validateModel(fields)).toEqual({});
    expect(modelInput("p1", fields)).toMatchObject({
      contextWindow: 128000,
      inputPricePerMTok: 0,
      outputPricePerMTok: 0.5,
    });
  });
});
