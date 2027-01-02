pragma Singleton
import QtQuick
import QtWebSockets

// The windows' end of the bridge, for a desktop without Quickshell: one WebSocket to the rimokon that
// opened them (core/internal/qthost). It starts their programs, watches their files and passes on what
// another rimokon asks of them. The types in Quickshell/ beside this folder, named as Quickshell's are,
// are the windows' way to it.
QtObject {
  id: bridge

  property var env: ({})       // the variables that the windows read
  property var app: null       // the root of the windows
  property url page

  // `file` has the address of the bridge, with the word that works once, and the windows to open
  function begin(file) {
    Qt.application.name = "Rimokon"      // what the desktop calls the windows (X11),
    Qt.application.domain = "rimokon"    // and on Wayland: rimokon.qml
    let request = new XMLHttpRequest()
    request.open("GET", "file://" + file.split("/").map(encodeURIComponent).join("/"), false)
    request.send()
    let invitation = JSON.parse(request.responseText)
    page = invitation.page
    socket.url = invitation.door
    socket.active = true
  }
  function open() {
    let component = Qt.createComponent(page)
    if (component.status === Component.Ready) app = component.createObject(null)
    send(app ? { say: "opened" } : { say: "broken", text: component.errorString() })
  }
  function send(message) { if (socket.status === WebSocket.Open) socket.sendTextMessage(JSON.stringify(message)) }

  readonly property WebSocket socket: WebSocket {
    active: false
    // Without the bridge nothing in the windows works: they go with it
    onStatusChanged: function(status) { if (status === WebSocket.Closed || status === WebSocket.Error) Qt.exit(1) }
    onTextMessageReceived: function(message) { bridge.hear(JSON.parse(message)) }
  }

  // ---- the programs, by the number each start gets ----
  property var programs: ({})
  property int last: 0
  function run(process) {
    let number = ++last
    programs[number] = process
    send({ say: "run", id: number, argv: Array.from(process.command, String), env: process.environment || {}, stdin: process.stdinEnabled })
    return number
  }
  // Its Process is gone: nobody hears it any more
  function drop(number) {
    delete programs[number]
    send({ say: "kill", id: number })
  }

  // ---- the files that are watched, by path ----
  property var watched: ({})
  function watch(path, file) {
    if (!watched[path]) { watched[path] = []; send({ say: "watch", path: path }) }
    watched[path].push(file)
  }
  function unwatch(path, file) {
    let left = (watched[path] || []).filter(function(f) { return f !== file })
    if (left.length > 0) watched[path] = left
    else if (watched[path]) { delete watched[path]; send({ say: "unwatch", path: path }) }
  }

  // ---- what another rimokon asks (IpcHandler), by its target ----
  property var handlers: ({})
  // Quickshell makes each argument what the function says it takes. That can't be read here, and a "false" would count
  // as true
  function argument(text) { return text === "true" ? true : text === "false" ? false : text }
  function answer(call) {
    let handler = handlers[call.target], result
    // An app from before an update may know less than the rimokon that asks. That one knows these words (Quickshell's)
    if (!handler) result = "Target not found."
    else if (typeof handler[call.function] !== "function") result = "Function not found."
    else try {
      result = handler[call.function].apply(handler, (call.args || []).map(argument))
    } catch (e) {
      console.warn(e)
      send({ say: "refuse", id: call.id, text: "the window couldn't do it" })
      return
    }
    send({ say: "answer", id: call.id, text: result === undefined || result === null ? "" : String(result) })
  }

  function hear(message) {
    let program = message.id === undefined ? null : programs[message.id]
    switch (message.say) {
    case "hello": env = message.env; open(); break
    case "env": env = Object.assign({}, env, message.env); break
    case "started": if (program) program._began(message.pid); break
    case "out": if (program && program.stdout) program.stdout._take(message.text); break
    case "err": if (program && program.stderr) program.stderr._take(message.text); break
    case "ended": delete programs[message.id]; if (program) program._over(message.code, message.killed === true); break
    case "missing": delete programs[message.id]; if (program) program._missing(); break
    case "changed": (watched[message.path] || []).slice().forEach(function(file) { file.fileChanged() }); break
    case "call": answer(message); break
    }
  }
}
