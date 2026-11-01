from .conftest import call


def test_create_note_validates_input(client, ring) -> None:
    res = call(client, "create_note", ring.token(scp="tool:create_note"), {"title": ""})
    assert res.status_code == 400
    assert res.json()["error"]["code"] == "VALIDATION_FAILED"
    extra = call(client, "create_note", ring.token(scp="tool:create_note"), {"title": "a", "kb_id": "x"})
    assert extra.status_code == 400


def test_create_note_is_idempotent(client, ring) -> None:
    first = call(
        client, "create_note", ring.token(scp="tool:create_note"), {"title": "Mua sữa"}, key="a" * 64
    )
    again = call(
        client, "create_note", ring.token(scp="tool:create_note"), {"title": "Mua sữa"}, key="a" * 64
    )
    other = call(
        client, "create_note", ring.token(scp="tool:create_note"), {"title": "Mua sữa"}, key="b" * 64
    )
    assert first.json()["id"] == again.json()["id"]
    assert other.json()["id"] != first.json()["id"]
    assert client.get("/healthz").json() == {"status": "ok", "notes": 2}


def test_note_keys_are_scoped_by_verified_organization(client, ring) -> None:
    first = call(client, "create_note", ring.token(scp="tool:create_note"), {"title": "a"}, key="a" * 64)
    other = call(
        client,
        "create_note",
        ring.token(scp="tool:create_note", extra={"oid": "org-b"}),
        {"title": "b"},
        key="a" * 64,
    )
    assert first.status_code == other.status_code == 200
    assert first.json()["id"] != other.json()["id"]


def test_manifest_input_limits_and_missing_idempotency_key(client, ring) -> None:
    assert call(client, "echo_time", ring.token(), {"note": "x" * 201}).status_code == 400
    assert call(client, "echo_time", ring.token(), {"org_id": "other"}).status_code == 400
    token = ring.token(scp="tool:create_note")
    for body in ({"title": "x" * 121}, {"title": "ok", "body": "x" * 2001}, {"title": 1}):
        assert call(client, "create_note", token, body, key="a" * 64).status_code == 400
    response = client.post(
        "/tools/create_note", json={"title": "ok"}, headers={"Authorization": f"Bearer {token}"}
    )
    assert response.status_code == 400
    assert response.json()["error"]["code"] == "VALIDATION_FAILED"
