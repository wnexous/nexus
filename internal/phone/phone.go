// Package phone is how agents and people use the phones: real Androids, each
// a container of redroid on a server that Nexus reaches by SSH, with what was
// installed and logged in kept in its own volume. Nexus talks to each one
// with adb, on the server itself: the phone's port is only on that server's
// loopback. An agent drives one with tools that read the screen as text; a
// person watches it live and touches it at any moment.
package phone

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nexus/internal/caller"
	"nexus/internal/connection/ssh"
	"nexus/internal/db"
)

const (
	// Image is the Android that a phone runs, made on its server by building:
	// android, with what runs the apps made only for ARM, which are many, on
	// the processors of servers. The image of 14 has that and the one of 15
	// doesn't, though it says it does: such an app closed as it opened.
	Image = "nexus-phone:15"
	// android is the newest that starts with no graphics card. 16 doesn't:
	// what draws its screen ends right away with "output buffer not gpu
	// writeable".
	android = "redroid/redroid:15.0.0_64only-latest"
	withARM = "redroid/redroid:14.0.0_64only-latest"
	// Memory is the most memory a phone takes on its server.
	Memory = "4g"
	// User is a person at the web page, as a driver, when it isn't known
	// which: user:<handle> is one that is.
	User = caller.User

	idleTime  = 30 * time.Minute // without use, a phone stops by itself
	driveTime = 2 * time.Minute  // whoever acted in it keeps it this long
	leaveTime = 15 * time.Second // a person who doesn't watch it any more, this long
	bootTime  = 3 * time.Minute
	pullTime  = 15 * time.Minute // the first phone of a server downloads Android
	callTime  = 30 * time.Second
	maxOutput = 16 << 20
)

// Mistake is what went wrong for whoever asked, said so that a model knows
// what to do next.
type Mistake string

func (m Mistake) Error() string { return string(m) }

// Manager knows the phones and runs what is done in them.
type Manager struct {
	pool *pgxpool.Pool
	q    *db.Queries

	mu     sync.Mutex
	phones map[string]*Phone
}

// New returns the manager of the phones.
func New(pool *pgxpool.Pool) *Manager {
	return &Manager{pool: pool, q: db.New(pool), phones: map[string]*Phone{}}
}

// Phone is what Nexus knows of a phone while it runs.
type Phone struct {
	m    *Manager
	slug string

	acting   sync.Mutex // one action at a time
	starting sync.Mutex

	mu       sync.Mutex
	running  bool
	booting  bool
	used     time.Time
	driver   string // who acted last: an agent as agent:<slug>, or a person
	drove    time.Time
	waiting  string    // the agent, by its slug, to tell when the person gives it back
	elements []Element // of the last screen read, by number
	viewers  map[*Viewer]bool
	film     *film              // while someone watches its video
	stopLive context.CancelFunc // ends its pictures, while someone watches those
	shell    *shell
}

// get returns what Nexus knows of a phone, making it if needed.
func (m *Manager) get(slug string) *Phone {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.phones[slug]
	if p == nil {
		p = &Phone{m: m, slug: slug, viewers: map[*Viewer]bool{}}
		m.phones[slug] = p
	}
	return p
}

// State is how a phone is now.
type State struct {
	Running bool   `json:"running"`
	Booting bool   `json:"booting"`
	Driver  string `json:"driver"`            // who acted last, while it counts: agent:<slug> or user:<handle>
	Waiting string `json:"waiting,omitempty"` // the slug of the agent that waits for the person
	Viewers int    `json:"viewers"`           // people watching it
}

// State tells how a phone is now.
func (m *Manager) State(slug string) State {
	p := m.get(slug)
	p.mu.Lock()
	defer p.mu.Unlock()
	s := State{Running: p.running, Booting: p.booting, Waiting: p.waiting, Viewers: len(p.viewers)}
	if time.Since(p.drove) < driveTime {
		s.Driver = p.driver
	}
	return s
}

// Container is the name of a phone's container, and of its volume.
func Container(slug string) string { return "nexus-phone-" + slug }

// where returns a phone's row and the server it runs on.
func (m *Manager) where(ctx context.Context, slug string) (db.Phone, db.Connection, error) {
	row, err := m.q.GetPhone(ctx, slug)
	if err != nil {
		return row, db.Connection{}, err
	}
	c, err := m.q.GetConnection(ctx, row.Environment)
	return row, c, err
}

// run runs a command on a server and returns what it wrote. A command that
// fails is an error with what it wrote to the errors.
func run(ctx context.Context, c db.Connection, command string, timeout time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var out capped
	result, err := ssh.Stream(ctx, c, command, strings.NewReader(""), &out)
	switch {
	case err != nil && ctx.Err() == nil:
		return nil, Mistake("the phone's server didn't answer: " + err.Error())
	case err != nil:
		return nil, err
	case result.TimedOut:
		return nil, Mistake("the phone took too long to answer")
	case result.ExitCode != 0:
		return out.Bytes(), failed(result.Stderr, out.String())
	}
	return out.Bytes(), nil
}

// failed is a command that failed, said by what it wrote.
func failed(stderr, stdout string) error {
	said := strings.TrimSpace(stderr)
	if said == "" {
		said = strings.TrimSpace(stdout)
	}
	if len(said) > 400 {
		said = said[:400] + "…"
	}
	if said == "" {
		said = "it failed without saying why"
	}
	return Mistake(said)
}

// capped keeps what a command writes, up to maxOutput.
type capped struct{ bytes.Buffer }

func (c *capped) Write(p []byte) (int, error) {
	if c.Len()+len(p) > maxOutput {
		return 0, Mistake("the phone answered too much")
	}
	return c.Buffer.Write(p)
}

// quote makes s one word for a shell.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// adb is the start of a command for a phone's adb, on its server: it
// connects first, which is quick when it already is.
func adb(row db.Phone) string {
	at := "127.0.0.1:" + strconv.Itoa(int(row.Port))
	return "adb connect " + at + " >/dev/null 2>&1; adb -s " + at + " "
}

// device runs a command in the phone's own shell.
func device(row db.Phone, command string) string {
	return adb(row) + "shell " + quote(command)
}

// needs is what a server must have for phones, checked before each start.
const needs = `command -v docker >/dev/null || { echo "the server has no docker" >&2; exit 3; }
command -v adb >/dev/null || { echo "the server has no adb: install it, like sudo apt install adb" >&2; exit 3; }
grep -qw binder /proc/filesystems || { echo "the server's kernel has no binder: load it with sudo modprobe binder_linux devices=binder,hwbinder,vndbinder (on Ubuntu, from the package linux-modules-extra of its kernel)" >&2; exit 3; }
`

// building makes Image, once on each server.
var building = "docker image inspect " + Image + " >/dev/null 2>&1 || printf '%s\\n' " + quote("FROM "+withARM+" AS arm") + " " + quote("FROM "+android) + " " +
	quote("COPY --from=arm /system/bin/arm64 /system/bin/arm64") + " " +
	quote("COPY --from=arm /system/bin/ndk_translation_program_runner_binfmt_misc_arm64 /system/bin/") + " " +
	quote("COPY --from=arm /system/etc/binfmt_misc /system/etc/binfmt_misc") + " " +
	quote("COPY --from=arm /system/etc/ld.config.arm64.txt /system/etc/") + " " +
	quote("COPY --from=arm /system/etc/init/ndk_translation.rc /system/etc/init/") + " " +
	quote("COPY --from=arm /system/lib64/arm64 /system/lib64/arm64") + " " +
	quote("COPY --from=arm /system/lib64/libnb.so /system/lib64/libndk_translation*.so /system/lib64/") +
	" | docker build -q -t " + Image + " - >/dev/null || exit 1\n"

// starting is the command that starts a phone's container, making it if it
// isn't there. One made before phones drew at frameRate is made again, of the
// same Android, and one of android alone is made again of Image: all it has
// is in its volume, which has the same name, so that docker has to be told
// which of the two is asked for.
func starting(row db.Phone) string {
	return fmt.Sprintf(`make() { [ "$1" != %[4]s ] || { %[9]s}
docker run -d --privileged --name %[1]s --memory %[2]s -p 127.0.0.1:%[3]d:5555 -v %[1]s:/data "$1" androidboot.redroid_width=%[5]d androidboot.redroid_height=%[6]d androidboot.redroid_dpi=%[7]d androidboot.redroid_fps=%[8]d androidboot.redroid_gpu_mode=guest >/dev/null; }
if ! docker container inspect %[1]s >/dev/null 2>&1; then make %[4]s; exit; fi
image=$(docker container inspect -f '{{.Config.Image}}' %[1]s)
if [ "$image" = %[10]s ]; then image=%[4]s
elif docker container inspect -f '{{json .Config.Cmd}}' %[1]s | grep -q 'redroid_fps=%[8]d"'; then docker start %[1]s >/dev/null; exit; fi
if docker rm %[1]s >/dev/null 2>&1; then make "$image"; else docker start %[1]s >/dev/null; fi`,
		Container(row.Slug), Memory, row.Port, Image, row.Width, row.Height, row.Dpi, frameRate, building, android)
}

// zoned puts a phone in Nexus's time zone, for its clock to be right. A phone
// is made in GMT: one in another zone had it chosen by someone, and keeps it.
func zoned(zone string) string {
	if zone == "" {
		return ""
	}
	return `; [ "$(getprop persist.sys.timezone)" != GMT ] || cmd alarm set-timezone ` + quote(zone)
}

// Start starts a phone, making its container the first time, and waits for
// Android to be ready.
func (m *Manager) Start(ctx context.Context, slug, who string) error {
	row, c, err := m.where(ctx, slug)
	if err != nil {
		return err
	}
	if !row.Enabled {
		return Mistake("this phone is off")
	}
	p := m.get(slug)
	p.starting.Lock()
	defer p.starting.Unlock()
	p.mu.Lock()
	if p.running && !p.booting {
		p.used = time.Now()
		p.mu.Unlock()
		return nil
	}
	p.booting = true
	p.mu.Unlock()
	m.Changed(slug)
	defer func() {
		p.mu.Lock()
		p.booting = false
		p.mu.Unlock()
		m.Changed(slug)
	}()

	if _, err := run(ctx, c, needs+starting(row), pullTime); err != nil {
		return err
	}
	at := "127.0.0.1:" + strconv.Itoa(int(row.Port))
	boot := fmt.Sprintf(`for i in $(seq %d); do
adb connect %[2]s >/dev/null 2>&1
[ "$(adb -s %[2]s shell getprop sys.boot_completed 2>/dev/null | tr -d '\r')" = 1 ] && exit 0
sleep 1
done
echo "Android didn't finish starting" >&2; exit 1`, int(bootTime/time.Second)-10, at)
	if _, err := run(ctx, c, boot, bootTime); err != nil {
		return err
	}
	// The screen never goes off by itself: nobody holds this phone.
	run(ctx, c, device(row, "settings put system screen_off_timeout 2147483647; svc power stayon true; input keyevent KEYCODE_WAKEUP; wm dismiss-keyguard"+zoned(os.Getenv("TZ"))), callTime)
	p.mu.Lock()
	p.running, p.used = true, time.Now()
	p.mu.Unlock()
	log.Printf("phone %s: started by %s", slug, who)
	return nil
}

// Stop stops a phone. What it has is kept, for the next start.
func (m *Manager) Stop(ctx context.Context, slug, who string) error {
	_, c, err := m.where(ctx, slug)
	if err != nil {
		return err
	}
	p := m.get(slug)
	p.endLive()
	_, err = run(ctx, c, "docker stop -t 15 "+Container(slug)+" >/dev/null 2>&1; true", time.Minute)
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.running, p.elements = false, nil
	p.mu.Unlock()
	m.release(p)
	m.Changed(slug)
	log.Printf("phone %s: stopped by %s", slug, who)
	return nil
}

// Forget deletes a phone's container and what it had: apps, logins, files.
func (m *Manager) Forget(ctx context.Context, slug string) error {
	_, c, err := m.where(ctx, slug)
	if err != nil {
		return err
	}
	p := m.get(slug)
	p.endLive()
	name := Container(slug)
	if _, err := run(ctx, c, "docker rm -f "+name+" >/dev/null 2>&1; docker volume rm "+name+" >/dev/null 2>&1; true", time.Minute); err != nil {
		return err
	}
	m.mu.Lock()
	delete(m.phones, slug)
	m.mu.Unlock()
	return nil
}

// ready returns a phone that is running, for who acts in it: an agent's
// action waits for no person, and a person's takes it.
func (m *Manager) ready(ctx context.Context, slug, who string) (*Phone, db.Phone, db.Connection, error) {
	row, c, err := m.where(ctx, slug)
	if err != nil {
		return nil, row, c, err
	}
	if !row.Enabled {
		return nil, row, c, Mistake("this phone is off")
	}
	p := m.get(slug)
	p.mu.Lock()
	running := p.running && !p.booting
	by := p.driver
	refused := !caller.IsPerson(who) && caller.IsPerson(by) && time.Since(p.drove) < driveTime
	if refused {
		p.waiting = strings.TrimPrefix(who, "agent:")
	}
	p.mu.Unlock()
	if refused {
		m.stated(p)
		return nil, row, c, Mistake(fmt.Sprintf("%s is using this phone now. Don't try again: you get an event phone.%s.returned when they give it back. End your turn, or go on with something else.", caller.Named(by), slug))
	}
	if !running {
		if err := m.Start(ctx, slug, who); err != nil {
			return nil, row, c, err
		}
	}
	p.mu.Lock()
	changed := p.driver != who || time.Since(p.drove) >= driveTime
	p.driver, p.drove, p.used = who, time.Now(), time.Now()
	p.mu.Unlock()
	if changed {
		m.stated(p)
	}
	return p, row, c, nil
}

// Screenshot is what the phone shows now, as a PNG. An agent's look starts
// the phone and counts as using it; a person's, as the page's previews, only
// looks, and finds it stopped if it is.
func (m *Manager) Screenshot(ctx context.Context, slug, who string) ([]byte, error) {
	if !caller.IsPerson(who) {
		_, row, c, err := m.ready(ctx, slug, who)
		if err != nil {
			return nil, err
		}
		return run(ctx, c, adb(row)+"exec-out screencap -p", callTime)
	}
	row, c, err := m.where(ctx, slug)
	if err != nil {
		return nil, err
	}
	if s := m.State(slug); !s.Running || s.Booting {
		return nil, Mistake("the phone is stopped")
	}
	return run(ctx, c, adb(row)+"exec-out screencap -p", callTime)
}

// Run keeps the phones until ctx ends: it learns which were left running and
// stops the ones nobody uses, and gives back the ones whose person is gone.
func (m *Manager) Run(ctx context.Context) error {
	m.find(ctx)
	tick, look := time.NewTicker(time.Minute), time.NewTicker(5*time.Second)
	defer tick.Stop()
	defer look.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-look.C:
			m.settle(time.Now())
			continue
		case <-tick.C:
		}
		m.mu.Lock()
		var idle []string
		for slug, p := range m.phones {
			p.mu.Lock()
			if p.running && !p.booting && len(p.viewers) == 0 && time.Since(p.used) > idleTime {
				idle = append(idle, slug)
			}
			p.mu.Unlock()
		}
		m.mu.Unlock()
		for _, slug := range idle {
			if err := m.Stop(ctx, slug, "nexus"); err != nil && ctx.Err() == nil {
				log.Printf("phone %s: stopping it, unused: %v", slug, err)
			}
		}
	}
}

var running = regexp.MustCompile(`^nexus-phone-([a-z0-9][a-z0-9_-]*)$`)

// find learns which phones are running, on each server that has one.
func (m *Manager) find(ctx context.Context) {
	rows, err := m.q.ListPhones(ctx)
	if err != nil {
		log.Printf("phones: %v", err)
		return
	}
	servers := map[string]bool{}
	for _, row := range rows {
		servers[row.Environment] = true
	}
	for server := range servers {
		c, err := m.q.GetConnection(ctx, server)
		if err != nil {
			continue
		}
		out, err := run(ctx, c, `docker ps --filter name=nexus-phone- --format '{{.Names}}'`, callTime)
		if err != nil {
			log.Printf("phones: on %s: %v", server, err)
			continue
		}
		for line := range strings.Lines(string(out)) {
			if match := running.FindStringSubmatch(strings.TrimSpace(line)); match != nil {
				p := m.get(match[1])
				p.mu.Lock()
				p.running, p.used = true, time.Now()
				p.mu.Unlock()
			}
		}
	}
}

// Take makes who, a person, the driver of a phone, and Give ends it.
func (m *Manager) Take(who, slug string) { m.taken(m.get(slug), who) }

func (m *Manager) Give(who, slug string) {
	p := m.get(slug)
	p.mu.Lock()
	theirs := p.driver == who
	p.mu.Unlock()
	if theirs {
		m.release(p)
	}
}

// settle lets go of the phones whose driver did nothing for a while, or is a
// person who watches it no more: who watches sees it, and an agent that
// waits is told.
func (m *Manager) settle(now time.Time) {
	m.mu.Lock()
	var left []*Phone
	for _, p := range m.phones {
		p.mu.Lock()
		if p.driver != "" && (now.Sub(p.drove) >= driveTime || caller.IsPerson(p.driver) && !p.attended() && now.Sub(p.used) >= leaveTime) {
			left = append(left, p)
		}
		p.mu.Unlock()
	}
	m.mu.Unlock()
	for _, p := range left {
		m.release(p)
	}
}

// attended tells whether the person who drives a phone watches it: another
// may go on watching when they leave. The caller holds p.mu.
func (p *Phone) attended() bool {
	for v := range p.viewers {
		if v.who == p.driver {
			return true
		}
	}
	return false
}

// release leaves a phone with nobody, and tells the agent that waits for it.
func (m *Manager) release(p *Phone) {
	p.mu.Lock()
	agent, who := p.waiting, p.driver
	p.driver, p.waiting = "", ""
	p.mu.Unlock()
	if agent != "" {
		told, _ := json.Marshal(map[string]string{"phone": p.slug,
			"what": caller.Named(who) + " is done with the phone. That doesn't prove that what you needed happened: read the screen with phone_read before going on."})
		if _, err := m.q.CreateEvent(context.Background(), db.CreateEventParams{
			EventType: "phone." + p.slug + ".returned", Context: string(told), Agents: []string{agent}, Source: "phone:" + p.slug,
		}); err != nil {
			log.Printf("phone %s: telling %s that it was given back: %v", p.slug, agent, err)
		}
	}
	m.stated(p)
}

// Changed tells the web app that a phone changed.
func (m *Manager) Changed(slug string) {
	if _, err := m.pool.Exec(context.Background(), "SELECT pg_notify('phones', $1)", slug); err != nil {
		log.Printf("phone %s: %v", slug, err)
	}
}

// Drop forgets a phone that was deleted while Nexus knew it.
func (m *Manager) Drop(slug string) {
	m.mu.Lock()
	p := m.phones[slug]
	delete(m.phones, slug)
	m.mu.Unlock()
	if p != nil {
		p.endLive()
	}
}
