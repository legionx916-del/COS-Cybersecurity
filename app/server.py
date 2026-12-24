"""Flask front door for the COS ISI chat loop."""

import os
from functools import wraps

from flask import Flask, jsonify, render_template_string, request

from firewall import list_business_profiles
from isi import debate_and_synthesize
from keyvault import _resolve_home, list_configured_providers, save_key

app = Flask(__name__)
app.config["MAX_CONTENT_LENGTH"] = 64 * 1024  # 64KB request body cap

ADMIN_TOKEN_PATH = os.path.join(_resolve_home(), "keyvault", ".admin_token")


def _load_admin_token():
    if not os.path.exists(ADMIN_TOKEN_PATH):
        return None
    with open(ADMIN_TOKEN_PATH) as f:
        return f.read().strip()


def require_admin_token(fn):
    @wraps(fn)
    def wrapper(*args, **kwargs):
        expected = _load_admin_token()
        if not expected:
            return jsonify({"error": "admin token not configured — run setup_keys_auth.sh first"}), 503
        provided = request.headers.get("Authorization", "")
        if provided.startswith("Bearer "):
            provided = provided[len("Bearer "):]
        if not provided or provided != expected:
            return jsonify({"error": "unauthorized"}), 401
        return fn(*args, **kwargs)

    return wrapper


PAGE = r"""<!doctype html><html><head><title>ISI Chat — COS-Cybersecurity</title>
<style>body{font-family:sans-serif;max-width:700px;margin:40px auto;padding:0 16px}
#chat{border:1px solid #ccc;min-height:300px;padding:12px;margin-bottom:12px;white-space:pre-wrap}
input,select{width:100%;padding:8px;margin:4px 0}</style></head><body>
<h2>ISI Chat Interface</h2>
<label>Business profile: <select id="biz"><option value="default">default</option></select></label>
<div id="chat"></div>
<input id="msg" placeholder="Type a message..." onkeydown="if(event.key=='Enter')send()">
<button onclick="send()">Send</button>
<script>
async function loadProfiles(){
  try{
    const r = await fetch('/profiles');
    const d = await r.json();
    const sel = document.getElementById('biz');
    sel.innerHTML = '';
    (d.profiles && d.profiles.length ? d.profiles : ['default']).forEach(function(p){
      const o = document.createElement('option');
      o.value = p; o.textContent = p; sel.appendChild(o);
    });
  }catch(e){}
}
async function send(){
  const msg=document.getElementById('msg').value;
  const biz=document.getElementById('biz').value;
  const chat=document.getElementById('chat');
  chat.innerText+="\nYou: "+msg;
  document.getElementById('msg').value="";
  try{
    const r=await fetch('/chat',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({message:msg,business:biz})});
    const d=await r.json();
    chat.innerText+="\nISI: "+(d.reply || d.error || 'no reply');
  }catch(e){
    chat.innerText+="\nISI: [request failed]";
  }
}
loadProfiles();
</script></body></html>"""


@app.errorhandler(413)
def too_large(e):
    return jsonify({"error": "request body exceeds 64KB limit"}), 413


@app.route("/")
def home():
    return render_template_string(PAGE)


@app.route("/health")
def health():
    return jsonify({"status": "ONLINE", "providers": list_configured_providers()})


@app.route("/profiles")
def profiles():
    return jsonify({"profiles": list_business_profiles()})


@app.route("/chat", methods=["POST"])
def chat():
    data = request.json or {}
    reply = debate_and_synthesize(
        data.get("message", ""),
        data.get("business", "default"),
        request_ip=request.remote_addr or "127.0.0.1",
    )
    return jsonify({"reply": reply})


@app.route("/setkey", methods=["POST"])
@require_admin_token
def setkey():
    data = request.json or {}
    provider = data.get("provider")
    key = data.get("key")
    if not provider or not key:
        return jsonify({"error": "provider and key are required"}), 400
    save_key(provider, key)
    return jsonify({"ok": True, "providers_configured": list_configured_providers()})


if __name__ == "__main__":
    app.run(host="0.0.0.0", port=int(os.environ.get("COS_PORT", "8080")))
