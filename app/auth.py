"""OIDC 登录（授权码 + PKCE）。

未配置 OIDC_ISSUER 时保持原来的局域网免登录模式。所有配置来自环境变量，
部署时由 .env 注入；客户端密钥与签名密钥不得写进代码或仓库。
"""
from __future__ import annotations

import base64
import hashlib
import hmac
import html
import json
import os
import secrets
import ssl
import time
import urllib.error
import urllib.parse
import urllib.request
from dataclasses import dataclass

import jwt
from fastapi import APIRouter, Request
from fastapi.responses import HTMLResponse, JSONResponse, RedirectResponse

SESSION_COOKIE = "bom_session"
STATE_COOKIE = "bom_oidc_state"
STATE_TTL = 600
DISCOVERY_TTL = 3600
JWKS_TTL = 3600


class OIDCError(Exception):
    """登录流程中的可展示错误（不包含密钥或令牌）。"""


def _env(name: str, default: str = "") -> str:
    return (os.environ.get(name) or default).strip()


def _csv(value: str) -> tuple:
    return tuple(x.strip().lower() for x in value.split(",") if x.strip())


@dataclass(frozen=True)
class Config:
    issuer: str
    client_id: str
    client_secret: str
    scopes: str
    redirect_uri: str
    allowed_users: tuple
    required_roles: tuple
    ca_bundle: str
    session_secret: str
    session_max_age: int
    cookie_secure: str

    @property
    def enabled(self) -> bool:
        return bool(self.issuer)


def load_config() -> Config:
    issuer = _env("OIDC_ISSUER").rstrip("/")
    client_id = _env("OIDC_CLIENT_ID")
    client_secret = _env("OIDC_CLIENT_SECRET")
    session_secret = _env("AUTH_SESSION_SECRET")
    if issuer and not (client_id and client_secret and session_secret):
        raise RuntimeError(
            "OIDC 已启用但配置不完整：需要 OIDC_CLIENT_ID、OIDC_CLIENT_SECRET、AUTH_SESSION_SECRET"
        )
    try:
        max_age = int(_env("AUTH_SESSION_MAX_AGE_SECONDS", "604800"))
    except ValueError:
        max_age = 604800
    secure = _env("AUTH_COOKIE_SECURE", "auto").lower()
    if secure not in ("auto", "true", "false"):
        secure = "auto"
    return Config(
        issuer=issuer,
        client_id=client_id,
        client_secret=client_secret,
        scopes=_env("OIDC_SCOPES", "openid profile email"),
        redirect_uri=_env("OIDC_REDIRECT_URI"),
        allowed_users=_csv(_env("OIDC_ALLOWED_USERS")),
        required_roles=_csv(_env("OIDC_REQUIRED_ROLES")),
        ca_bundle=_env("OIDC_CA_BUNDLE"),
        session_secret=session_secret,
        session_max_age=max(300, min(max_age, 365 * 86400)),
        cookie_secure=secure,
    )


CFG = load_config()
router = APIRouter()
_discovery: dict = {"at": 0.0, "data": None}
_jwks: dict = {"at": 0.0, "data": None}


# ---------------------------------------------------------------- 基础工具
def _b64e(raw: bytes) -> str:
    return base64.urlsafe_b64encode(raw).rstrip(b"=").decode("ascii")


def _b64d(text: str) -> bytes:
    return base64.urlsafe_b64decode(text + "=" * (-len(text) % 4))


def _ssl_context() -> ssl.SSLContext:
    try:
        if CFG.ca_bundle:
            return ssl.create_default_context(cafile=CFG.ca_bundle)
        return ssl.create_default_context()
    except OSError as exc:
        raise OIDCError(f"CA 证书不可用：{exc}") from exc


def _request_json(url: str, timeout: float = 10.0) -> dict:
    req = urllib.request.Request(url, headers={"Accept": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=timeout, context=_ssl_context()) as resp:
            raw = resp.read(256 * 1024)
    except (urllib.error.URLError, OSError) as exc:
        raise OIDCError(f"无法连接身份服务：{exc}") from exc
    try:
        data = json.loads(raw)
    except ValueError as exc:
        raise OIDCError("身份服务返回了无法解析的数据") from exc
    if not isinstance(data, dict):
        raise OIDCError("身份服务返回了无法解析的数据")
    return data


def discovery_doc() -> dict:
    now = time.time()
    if _discovery["data"] and now - _discovery["at"] < DISCOVERY_TTL:
        return _discovery["data"]
    doc = _request_json(CFG.issuer + "/.well-known/openid-configuration")
    issuer = str(doc.get("issuer", "")).rstrip("/")
    for key in ("authorization_endpoint", "token_endpoint", "jwks_uri"):
        if not str(doc.get(key, "")).startswith(("http://", "https://")):
            raise OIDCError("身份服务发现文档缺少必要端点")
    if issuer != CFG.issuer:
        raise OIDCError("身份服务 issuer 与 OIDC_ISSUER 不一致")
    _discovery.update(at=now, data=doc)
    return doc


def _jwks_keys(uri: str, force: bool = False) -> list:
    now = time.time()
    if not force and _jwks["data"] and now - _jwks["at"] < JWKS_TTL:
        return _jwks["data"]
    doc = _request_json(uri)
    keys = doc.get("keys")
    if not isinstance(keys, list) or not keys:
        raise OIDCError("身份服务没有提供签名公钥")
    _jwks.update(at=now, data=keys)
    return keys


def _sign(payload: dict) -> str:
    body = _b64e(json.dumps(payload, separators=(",", ":"), sort_keys=True).encode())
    mac = hmac.new(CFG.session_secret.encode(), body.encode(), hashlib.sha256).digest()
    return body + "." + _b64e(mac)


def _unsign(token: str) -> dict | None:
    try:
        body, mac = token.split(".", 1)
        expected = hmac.new(CFG.session_secret.encode(), body.encode(), hashlib.sha256).digest()
        if not hmac.compare_digest(_b64d(mac), expected):
            return None
        payload = json.loads(_b64d(body))
        if not isinstance(payload, dict) or int(payload.get("exp", 0)) < time.time():
            return None
        return payload
    except (ValueError, TypeError, KeyError):
        return None


def current_session(request: Request) -> dict | None:
    if not CFG.enabled:
        return None
    token = request.cookies.get(SESSION_COOKIE)
    return _unsign(token) if token else None


def public_user(session: dict) -> dict:
    return {
        "username": session.get("username") or "",
        "name": session.get("name") or session.get("username") or "",
        "roles": session.get("roles") or [],
        "email": session.get("email"),
    }


def _cookie_secure(request: Request) -> bool:
    if CFG.cookie_secure == "true":
        return True
    if CFG.cookie_secure == "false":
        return False
    return request.url.scheme == "https"


def _set_cookie(resp: RedirectResponse | JSONResponse, name: str, value: str,
                max_age: int, request: Request) -> None:
    resp.set_cookie(
        name, value, max_age=max_age, path="/", httponly=True,
        samesite="lax", secure=_cookie_secure(request),
    )


def _safe_next(value: str) -> str:
    if not value or not value.startswith("/") or value.startswith("//") or "\\" in value:
        return "/"
    return value[:2000]


def _redirect_uri(request: Request) -> str:
    if CFG.redirect_uri:
        return CFG.redirect_uri
    return str(request.base_url).rstrip("/") + "/auth/callback"


def _escape(text) -> str:
    return html.escape(str(text), quote=True)


def _error_page(message: str, status: int = 400) -> HTMLResponse:
    body = f"""<!DOCTYPE html>
<html lang="zh-CN"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>登录失败 · 元件仓</title>
<style>
body{{margin:0;min-height:100vh;display:grid;place-items:center;background:#0d1017;color:#e9edf5;
font-family:-apple-system,"Segoe UI","Microsoft YaHei",system-ui,sans-serif;padding:24px}}
.card{{max-width:420px;width:100%;background:#171c27;border:1px solid #263043;border-radius:16px;padding:28px}}
h1{{font-size:18px;margin:0 0 10px}}p{{color:#8d97ab;font-size:14px;line-height:1.7;margin:0 0 18px}}
a{{display:inline-block;background:#6c9bff;color:#fff;text-decoration:none;padding:9px 16px;border-radius:10px;font-size:14px}}
</style></head><body><div class="card"><h1>登录失败</h1><p>{_escape(message)}</p>
<a href="/auth/login">重新登录</a></div></body></html>"""
    return HTMLResponse(body, status_code=status)


# ---------------------------------------------------------------- 认证接口
@router.get("/api/auth/me")
def auth_me(request: Request):
    if not CFG.enabled:
        return {"auth": "off", "authenticated": True, "user": None}
    session = current_session(request)
    return {
        "auth": "oidc",
        "authenticated": bool(session),
        "user": public_user(session) if session else None,
        "login_url": "/auth/login",
    }


@router.get("/auth/login")
def auth_login(request: Request, next: str = "/"):
    if not CFG.enabled:
        return RedirectResponse("/", status_code=303)
    try:
        doc = discovery_doc()
    except OIDCError as exc:
        return _error_page(str(exc), 502)
    state = secrets.token_urlsafe(32)
    nonce = secrets.token_urlsafe(32)
    verifier = secrets.token_urlsafe(64)
    challenge = _b64e(hashlib.sha256(verifier.encode()).digest())
    payload = {
        "s": state, "n": nonce, "v": verifier,
        "next": _safe_next(next), "exp": int(time.time()) + STATE_TTL,
    }
    params = {
        "response_type": "code",
        "client_id": CFG.client_id,
        "redirect_uri": _redirect_uri(request),
        "scope": CFG.scopes,
        "state": state,
        "nonce": nonce,
        "code_challenge": challenge,
        "code_challenge_method": "S256",
    }
    target = str(doc["authorization_endpoint"])
    target += ("&" if "?" in target else "?") + urllib.parse.urlencode(params)
    resp = RedirectResponse(target, status_code=303)
    _set_cookie(resp, STATE_COOKIE, _sign(payload), STATE_TTL, request)
    return resp


def _verify_id_token(id_token: str, doc: dict, expected_nonce: str, access_token: str) -> dict:
    try:
        header = jwt.get_unverified_header(id_token)
    except jwt.PyJWTError as exc:
        raise OIDCError("身份令牌格式无效") from exc
    if header.get("alg") != "RS256":
        raise OIDCError("身份令牌签名算法不受支持")
    kid = header.get("kid")
    key_data = None
    for force in (False, True):
        for item in _jwks_keys(str(doc["jwks_uri"]), force=force):
            if not kid or item.get("kid") == kid:
                key_data = item
                break
        if key_data is not None:
            break
    if key_data is None:
        raise OIDCError("找不到身份令牌对应的签名公钥")
    try:
        claims = jwt.decode(
            id_token,
            jwt.PyJWK(key_data, algorithm="RS256").key,
            algorithms=["RS256"],
            audience=CFG.client_id,
            issuer=doc["issuer"],
            leeway=60,
            options={"require": ["exp", "iat", "sub", "aud", "iss"]},
        )
    except jwt.PyJWTError as exc:
        raise OIDCError("身份令牌校验失败") from exc
    if not hmac.compare_digest(str(claims.get("nonce", "")), expected_nonce):
        raise OIDCError("登录请求校验失败（nonce 不匹配）")
    at_hash = claims.get("at_hash")
    if at_hash:
        expected = _b64e(hashlib.sha256(access_token.encode()).digest()[:16])
        if not hmac.compare_digest(str(at_hash), expected):
            raise OIDCError("身份令牌与访问令牌不匹配")
    return claims


@router.get("/auth/callback")
def auth_callback(request: Request, code: str = "", state: str = "", error: str = ""):
    if not CFG.enabled:
        return RedirectResponse("/", status_code=303)
    if error:
        return _error_page("登录已被取消或身份服务返回错误", 403)
    state_cookie = request.cookies.get(STATE_COOKIE)
    state_data = _unsign(state_cookie) if state_cookie else None
    if not state_data or not state or not hmac.compare_digest(str(state_data.get("s", "")), state):
        return _error_page("登录状态已失效，请重试", 400)
    if not code:
        return _error_page("身份服务没有返回授权码", 400)
    try:
        doc = discovery_doc()
        form = urllib.parse.urlencode({
            "grant_type": "authorization_code",
            "code": code,
            "redirect_uri": _redirect_uri(request),
            "client_id": CFG.client_id,
            "client_secret": CFG.client_secret,
            "code_verifier": state_data.get("v", ""),
        }).encode()
        req = urllib.request.Request(
            str(doc["token_endpoint"]), data=form,
            headers={"Accept": "application/json", "Content-Type": "application/x-www-form-urlencoded"},
        )
        try:
            with urllib.request.urlopen(req, timeout=10, context=_ssl_context()) as resp:
                token = json.loads(resp.read(256 * 1024))
        except (urllib.error.URLError, OSError, ValueError) as exc:
            raise OIDCError("换取身份令牌失败，请稍后重试") from exc
        if not isinstance(token, dict) or not token.get("id_token"):
            raise OIDCError("身份服务没有返回身份令牌")
        claims = _verify_id_token(str(token["id_token"]), doc, str(state_data.get("n", "")),
                                  str(token.get("access_token", "")))
    except OIDCError as exc:
        return _error_page(str(exc), 502)

    username = str(claims.get("preferred_username") or claims.get("name") or claims.get("sub"))
    roles = claims.get("roles")
    if not isinstance(roles, list):
        role = claims.get("role")
        roles = [role] if role else []
    roles = [str(r) for r in roles]
    if CFG.allowed_users and username.lower() not in CFG.allowed_users:
        return _error_page("该账号没有访问元件仓的权限", 403)
    if CFG.required_roles and not ({r.lower() for r in roles} & set(CFG.required_roles)):
        return _error_page("该账号的角色没有访问元件仓的权限", 403)

    session = {
        "sub": str(claims.get("sub")),
        "username": username,
        "name": str(claims.get("name") or username),
        "roles": roles,
        "email": claims.get("email"),
        "exp": int(time.time()) + CFG.session_max_age,
    }
    resp = RedirectResponse(_safe_next(str(state_data.get("next", "/"))), status_code=303)
    _set_cookie(resp, SESSION_COOKIE, _sign(session), CFG.session_max_age, request)
    resp.delete_cookie(STATE_COOKIE, path="/")
    return resp


@router.post("/auth/logout")
def auth_logout(request: Request):
    resp = JSONResponse({"ok": True})
    resp.delete_cookie(SESSION_COOKIE, path="/")
    return resp


# ---------------------------------------------------------------- 中间件辅助
PUBLIC_PATHS = {"/api/health", "/api/auth/me", "/auth/login", "/auth/callback", "/auth/logout"}


def is_public(path: str) -> bool:
    return not CFG.enabled or path in PUBLIC_PATHS or path.startswith("/auth/")


def unauthorized(request: Request):
    if request.url.path.startswith("/api/"):
        return JSONResponse({"detail": "未登录", "login_url": "/auth/login"}, status_code=401)
    target = request.url.path
    if request.url.query:
        target += "?" + request.url.query
    return RedirectResponse("/auth/login?next=" + urllib.parse.quote(target, safe=""), status_code=303)
