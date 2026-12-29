package mcadmin.meter;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStreamWriter;
import java.io.Writer;
import java.lang.instrument.ClassFileTransformer;
import java.lang.instrument.Instrumentation;
import java.lang.reflect.Method;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.StandardCopyOption;
import java.security.ProtectionDomain;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.Properties;
import java.util.function.Consumer;
import java.util.zip.GZIPOutputStream;

/**
 * Measures how long every single block and creature takes in a tick. It sleeps until MCAdmin asks by a file, changes two
 * methods of the game only for the time of the measurement and gives them back their original form afterwards.
 *
 * <p>The methods are found by texts inside of them, which are the same with every mod loader and in the obfuscated
 * game: the ticker of block entities ("Ticking block entity") and the tick of creatures ("tickNonPassenger").
 */
public final class Agent {
    static final String BEGIN = "mcadmin.begin", END = "mcadmin.end";
    private static final byte[] BLOCKS = "Ticking block entity".getBytes(StandardCharsets.UTF_8), TICKER = "Level ticker for ".getBytes(StandardCharsets.UTF_8);
    private static final byte[] LIVING = "tickNonPassenger".getBytes(StandardCharsets.UTF_8);
    private static final String[] BLOCK_NAMES = {"net.minecraft.world.level.chunk.LevelChunk$BoundTickingBlockEntity", "net.minecraft.class_2818$class_5563"};
    private static final String[] LIVING_NAMES = {"net.minecraft.server.level.ServerLevel", "net.minecraft.class_3218"};

    private final Instrumentation inst;
    private final File dir;
    private Class<?> blocks, living;
    private Method patch;

    private Agent(Instrumentation inst, File dir) {
        this.inst = inst;
        this.dir = dir;
    }

    /** The argument is the directory for questions and results. Nothing here may ever stop the game from starting. */
    public static void premain(String argument, final Instrumentation inst) {
        try {
            final Agent a = new Agent(inst, new File(argument));
            Thread t = new Thread(new Runnable() {
                @Override
                public void run() {
                    a.wait_();
                }
            }, "MCAdmin meter");
            t.setDaemon(true);
            t.setPriority(Thread.MIN_PRIORITY);
            t.start();
        } catch (Throwable e) {
            System.out.println("MCAdmin meter: " + e);
        }
    }

    private void wait_() {
        File ask = new File(dir, "ask");
        ask.delete();
        while (true) {
            try {
                Thread.sleep(500);
                if (!ask.isFile()) continue;
                String[] words = new String(Files.readAllBytes(ask.toPath()), StandardCharsets.UTF_8).trim().split(" ");
                ask.delete();
                String name = words[0];
                if (!name.matches("[0-9-]{5,30}")) continue;
                String text;
                try {
                    text = measure(Math.max(1, Math.min(300, Integer.parseInt(words[1]))), words.length > 2 && words[2].equals("1"));
                } catch (Throwable e) {
                    text = "{\"error\":" + quote(String.valueOf(e)) + "}";
                }
                File out = new File(dir, name + ".meter.new");
                try (Writer w = new OutputStreamWriter(new GZIPOutputStream(Files.newOutputStream(out.toPath())), StandardCharsets.UTF_8)) {
                    w.write(text);
                }
                Files.move(out.toPath(), new File(dir, name + ".meter").toPath(), StandardCopyOption.REPLACE_EXISTING);
            } catch (InterruptedException e) {
                return;
            } catch (Throwable e) {
                System.out.println("MCAdmin meter: " + e);
            }
        }
    }

    private String measure(int seconds, boolean sample) throws Exception {
        if (patch == null) patch = Inner.load();
        if (blocks == null || living == null) find();
        if (blocks == null && living == null) return "{\"error\":\"not found\"}";
        final Clock clock = new Clock();
        final Map<String, byte[]> targets = new HashMap<>();
        List<Class<?>> list = new ArrayList<>();
        for (Class<?> c : new Class<?>[] {blocks, living}) {
            if (c == null) continue;
            targets.put(c.getName().replace('.', '/'), c == blocks ? BLOCKS : LIVING);
            list.add(c);
        }
        final boolean[] on = {true};
        final int[] changed = {0};
        final String[] problem = {""};
        ClassFileTransformer change = new ClassFileTransformer() {
            @Override
            public byte[] transform(ClassLoader loader, String name, Class<?> c, ProtectionDomain d, byte[] b) {
                byte[] text = name == null || c == null || !on[0] ? null : targets.get(name);
                if (text == null) return null;
                try {
                    byte[] out = (byte[]) patch.invoke(null, b, new String(text, StandardCharsets.UTF_8), BEGIN, END);
                    if (out != null) changed[0]++;
                    return out;
                } catch (Throwable e) {
                    problem[0] = String.valueOf(e.getCause() == null ? e : e.getCause());
                    return null;
                }
            }
        };
        Properties p = System.getProperties();
        p.put(BEGIN, clock.begin);
        p.put(END, clock.end);
        Sampler sampler = null;
        long from = System.nanoTime();
        try {
            inst.addTransformer(change, true);
            inst.retransformClasses(list.toArray(new Class<?>[0]));
            if (changed[0] == 0) return "{\"error\":" + quote("no method found " + problem[0]) + "}";
            if (sample) {
                List<String> names = new ArrayList<>();
                for (Class<?> c : list) names.add(c.getName());
                sampler = new Sampler(clock, names);
                sampler.start();
            }
            from = System.nanoTime();
            Thread.sleep(seconds * 1000L);
        } finally {
            clock.on = false;
            if (sampler != null) sampler.on = false;
            on[0] = false;
            inst.removeTransformer(change);
            inst.retransformClasses(list.toArray(new Class<?>[0]));
        }
        double took = (System.nanoTime() - from) / 1e9;
        Thread.sleep(3000); // the last tick with the changed methods has ended
        p.remove(BEGIN);
        p.remove(END);
        return new Report(inst, clock, sampler).write(took);
    }

    /** Finds the two classes among those that the game has loaded, first by known names, then by their texts. */
    private void find() {
        Class<?>[] all = inst.getAllLoadedClasses();
        for (Class<?> c : all) {
            String n = c.getName();
            if (blocks == null && Arrays.asList(BLOCK_NAMES).contains(n)) blocks = c;
            if (living == null && Arrays.asList(LIVING_NAMES).contains(n)) living = c;
        }
        for (Class<?> c : all) {
            if (blocks != null && living != null) return;
            String n = c.getName();
            // Without a loader of mods the classes have short names without a package.
            if (c.getClassLoader() == null || c.isArray() || c.isInterface() || n.indexOf('.') >= 0 && !n.startsWith("net.minecraft.") || n.indexOf('/') >= 0) continue;
            byte[] b = bytes(c);
            if (b == null) continue;
            if (blocks == null && has(b, BLOCKS) && has(b, TICKER)) blocks = c;
            if (living == null && has(b, LIVING)) living = c;
        }
    }

    private static byte[] bytes(Class<?> c) {
        ClassLoader l = c.getClassLoader();
        try (InputStream in = l.getResourceAsStream(c.getName().replace('.', '/') + ".class")) {
            if (in == null) return null;
            return all(in);
        } catch (Throwable e) {
            return null;
        }
    }

    static byte[] all(InputStream in) throws IOException {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        byte[] b = new byte[16384];
        for (int n; (n = in.read(b)) > 0; ) out.write(b, 0, n);
        return out.toByteArray();
    }

    private static boolean has(byte[] b, byte[] word) {
        outer:
        for (int i = 0; i <= b.length - word.length; i++) {
            for (int j = 0; j < word.length; j++) if (b[i + j] != word[j]) continue outer;
            return true;
        }
        return false;
    }

    static String quote(String s) {
        StringBuilder b = new StringBuilder("\"");
        for (char c : s.toCharArray()) {
            if (c == '"' || c == '\\') b.append('\\').append(c);
            else if (c < 32) b.append(' ');
            else b.append(c);
        }
        return b.append('"').toString();
    }

    /** Opens a package of a named module to this program, so that fields can be read. Java 8 has no modules. */
    static void open(Instrumentation inst, Class<?> c) {
        try {
            Method get = Class.class.getMethod("getModule");
            Object m = get.invoke(c), mine = get.invoke(Agent.class);
            if (!(Boolean) m.getClass().getMethod("isNamed").invoke(m)) return;
            String n = c.getName(), pack = n.lastIndexOf('.') < 0 ? "" : n.substring(0, n.lastIndexOf('.'));
            for (Method r : Instrumentation.class.getMethods()) {
                if (r.getName().equals("redefineModule")) {
                    r.invoke(inst, m, Collections.emptySet(), Collections.emptyMap(), Collections.singletonMap(pack, Collections.singleton(mine)), Collections.emptySet(), Collections.emptyMap());
                }
            }
        } catch (Throwable e) {
            // the field stays closed and the dimension unknown
        }
    }

    /** Times of things. Only one thread is followed, the one that runs the game. */
    static final class Clock {
        volatile boolean on = true;
        volatile Thread game;
        volatile Object now;
        final Map<Object, long[]> times = new java.util.IdentityHashMap<>();
        private final Object[] things = new Object[64];
        private final long[] starts = new long[64];
        private int deep;

        final Consumer<Object> begin = new Consumer<Object>() {
            @Override
            public void accept(Object x) {
                if (!on || !mine()) return;
                if (deep == 64) deep = 0;
                things[deep] = x;
                now = x;
                starts[deep++] = System.nanoTime();
            }
        };
        final Consumer<Object> end = new Consumer<Object>() {
            @Override
            public void accept(Object x) {
                long t = System.nanoTime();
                if (!on || !mine()) return;
                int i = deep - 1;
                while (i >= 0 && things[i] != x) i--;
                if (i < 0) return;
                deep = i;
                now = i > 0 ? things[i - 1] : null;
                things[i] = null;
                t -= starts[i];
                long[] sum = times.get(x);
                if (sum == null) times.put(x, sum = new long[3]);
                sum[0] += t;
                sum[1]++;
                if (t > sum[2]) sum[2] = t;
            }
        };

        private boolean mine() {
            Thread t = Thread.currentThread();
            if (game == null) game = t;
            return game == t;
        }
    }

    /** Looks many times a second at what the game does right now for the thing that is being ticked. */
    static final class Sampler extends Thread {
        volatile boolean on = true;
        final Clock clock;
        final Map<Object, Map<String, int[]>> seen = new java.util.IdentityHashMap<>();
        final Map<Object, int[]> looks = new java.util.IdentityHashMap<>();

        private final List<String> names;

        Sampler(Clock clock, List<String> names) {
            super("MCAdmin sampler");
            this.names = names;
            this.clock = clock;
            setDaemon(true);
        }

        @Override
        public void run() {
            while (on) {
                try {
                    Thread.sleep(3);
                } catch (InterruptedException e) {
                    return;
                }
                Object x = clock.now;
                Thread game = clock.game;
                if (x == null || game == null) continue;
                StackTraceElement[] st = game.getStackTrace();
                if (clock.now != x) continue; // it was already doing something else
                Map<String, int[]> m = seen.get(x);
                if (m == null) {
                    if (seen.size() > 5000) continue;
                    seen.put(x, m = new HashMap<>());
                    looks.put(x, new int[1]);
                }
                looks.get(x)[0]++;
                List<String> once = new ArrayList<>();
                for (StackTraceElement e : st) {
                    String c = e.getClassName();
                    if (names.contains(c)) break; // the rest is the same for everything
                    if (c.startsWith("java.") || c.startsWith("jdk.") || c.startsWith("sun.") || c.startsWith("mcadmin.")) continue;
                    String s = c + "." + e.getMethodName();
                    if (once.contains(s)) continue;
                    once.add(s);
                    if (once.size() > 40) break;
                    int[] n = m.get(s);
                    if (n == null) m.put(s, n = new int[1]);
                    n[0]++;
                }
            }
        }
    }
}
