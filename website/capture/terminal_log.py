"""Run a command in a pseudo terminal, type scripted keys, log timed output as JSON lines."""
import fcntl, json, os, pty, select, struct, sys, termios, time

cols, rows, script = int(sys.argv[1]), int(sys.argv[2]), json.loads(sys.argv[3])
pid, fd = pty.fork()
if pid == 0:
    os.environ.update(TERM="xterm-256color", COLORTERM="truecolor", LANG="en_US.UTF-8")
    time.sleep(0.2)
    os.execvp(sys.argv[4], sys.argv[4:])
fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", rows, cols, 0, 0))
start = time.time()
end = script[-1][0]
pending = [s for s in script if s[1]]
while time.time() - start < end:
    while pending and time.time() - start >= pending[0][0]:
        os.write(fd, pending.pop(0)[1].encode())
    if select.select([fd], [], [], 0.03)[0]:
        try:
            data = os.read(fd, 65536)
        except OSError:
            break
        print(json.dumps([round(time.time() - start, 3), data.decode("latin-1")]), flush=True)
os.kill(pid, 15)
