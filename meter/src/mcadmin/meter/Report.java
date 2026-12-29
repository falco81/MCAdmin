package mcadmin.meter;

import java.lang.instrument.Instrumentation;
import java.lang.reflect.Field;
import java.lang.reflect.Modifier;
import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.Collections;
import java.util.Comparator;
import java.util.HashMap;
import java.util.HashSet;
import java.util.IdentityHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.UUID;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/** Turns measured objects into text. What an object is follows from how it describes itself in every version of the game. */
final class Report {
    private static final Pattern TICKER = Pattern.compile("Level ticker for (\\S+?)@.*?x=(-?\\d+), y=(-?\\d+), z=(-?\\d+)");
    private static final Pattern LIVING = Pattern.compile("^(.*?)\\['(.*)'/.*x=(-?[\\d.,]+), y=(-?[\\d.,]+), z=(-?[\\d.,]+)", Pattern.DOTALL);
    private static final Pattern KEY = Pattern.compile("^ResourceKey\\[minecraft:dimension / ([^\\]]+)\\]$");

    private final Instrumentation inst;
    private final Agent.Clock clock;
    private final Agent.Sampler sampler;
    private final Set<String> open = new HashSet<>();
    private final Map<Class<?>, List<Field>> fields = new HashMap<>();
    private final Map<Object, String> dims = new IdentityHashMap<>();

    Report(Instrumentation inst, Agent.Clock clock, Agent.Sampler sampler) {
        this.inst = inst;
        this.clock = clock;
        this.sampler = sampler;
    }

    String write(double seconds) {
        long ticks = 1;
        for (long[] t : clock.times.values()) ticks = Math.max(ticks, t[1]);
        StringBuilder out = new StringBuilder("{\"ticks\":" + ticks + ",\"seconds\":" + String.format(Locale.ROOT, "%.2f", seconds) + ",\"things\":[");
        boolean first = true;
        for (Map.Entry<Object, long[]> e : clock.times.entrySet()) {
            String s;
            try {
                s = thing(e.getKey(), e.getValue(), ticks);
            } catch (Throwable x) {
                continue; // it does not exist any more
            }
            if (s == null) continue;
            if (!first) out.append(',');
            first = false;
            out.append('\n').append(s);
        }
        return out.append("]}").toString();
    }

    private String thing(Object x, long[] t, long ticks) {
        String text = String.valueOf(x), kind, id, name = "";
        long a, b, c;
        Matcher m = TICKER.matcher(text);
        if (m.find()) {
            kind = "box";
            id = m.group(1);
            a = Long.parseLong(m.group(2));
            b = Long.parseLong(m.group(3));
            c = Long.parseLong(m.group(4));
        } else if ((m = LIVING.matcher(text)).find()) {
            kind = "npc";
            UUID u = uuid(x);
            id = u == null ? "" : u.toString();
            name = m.group(1);
            a = whole(m.group(3));
            b = whole(m.group(4));
            c = whole(m.group(5));
        } else return null;
        return "[\"" + kind + "\"," + Agent.quote(id) + "," + Agent.quote(dimension(x)) + "," + a + "," + b + "," + c + "," + String.format(Locale.ROOT, "%.3f", t[0] / 1000.0 / ticks) + "," + t[2] / 1000 + "," + t[1] + "," + Agent.quote(name) + "," + work(x) + "]";
    }

    private static long whole(String s) {
        return (long) Math.floor(Double.parseDouble(s.replace(",", ".")));
    }

    /** What the game was seen doing for this thing, the most frequent first. */
    private String work(final Object x) {
        final Map<String, int[]> m = sampler == null ? null : sampler.seen.get(x);
        if (m == null) return "null";
        List<Map.Entry<String, int[]>> l = new ArrayList<>(m.entrySet());
        Collections.sort(l, new Comparator<Map.Entry<String, int[]>>() {
            @Override
            public int compare(Map.Entry<String, int[]> p, Map.Entry<String, int[]> q) {
                return q.getValue()[0] - p.getValue()[0];
            }
        });
        StringBuilder out = new StringBuilder("[" + sampler.looks.get(x)[0]);
        for (int i = 0; i < Math.min(24, l.size()); i++) out.append(",[").append(Agent.quote(l.get(i).getKey())).append(',').append(l.get(i).getValue()[0]).append(']');
        return out.append(']').toString();
    }

    private List<Field> fieldsOf(Class<?> c) {
        List<Field> l = fields.get(c);
        if (l != null) return l;
        fields.put(c, l = new ArrayList<>());
        for (Class<?> k = c; k != null && k != Object.class && !k.getName().startsWith("java."); k = k.getSuperclass()) {
            if (open.add(k.getPackage() == null ? k.getName() : k.getPackage().getName())) Agent.open(inst, k);
            try {
                for (Field f : k.getDeclaredFields()) {
                    if (Modifier.isStatic(f.getModifiers()) || f.getType().isPrimitive() || f.getType().isArray()) continue;
                    f.setAccessible(true);
                    l.add(f);
                }
            } catch (Throwable e) {
                // a closed class is left out
            }
        }
        return l;
    }

    private UUID uuid(Object x) {
        for (Class<?> want = x.getClass(); want != null; want = null) {
            List<Field> l = fieldsOf(want);
            for (int i = l.size() - 1; i >= 0; i--) { // from the common ancestor of creatures
                if (l.get(i).getType() != UUID.class) continue;
                try {
                    Object u = l.get(i).get(x);
                    if (u != null) return (UUID) u;
                } catch (Throwable e) {
                    return null;
                }
            }
        }
        return null;
    }

    /** The name of the dimension: the nearest object that has a key of a dimension is the world. */
    private String dimension(Object x) {
        ArrayDeque<Object[]> todo = new ArrayDeque<>();
        todo.add(new Object[] {x, 0});
        Map<Object, Boolean> seen = new IdentityHashMap<>();
        for (int n = 0; !todo.isEmpty() && n < 600; n++) {
            Object[] o = todo.poll();
            String known = dims.get(o[0]);
            if (known != null) return known;
            for (Field f : fieldsOf(o[0].getClass())) {
                Object v;
                try {
                    v = f.get(o[0]);
                } catch (Throwable e) {
                    continue;
                }
                if (v == null || seen.put(v, true) != null || v.getClass().getName().startsWith("java.")) continue;
                String k = key(v);
                if (k != null) {
                    dims.put(o[0], k);
                    return k;
                }
                if ((Integer) o[1] < 3) todo.add(new Object[] {v, (Integer) o[1] + 1});
            }
        }
        return "";
    }

    private String key(Object v) {
        Class<?> c = v.getClass(), s = c.getSuperclass();
        if (s == null || s != Object.class && !s.getName().equals("java.lang.Record")) return null;
        List<Field> l = fieldsOf(c);
        if (l.size() != 2 || l.get(0).getType() != l.get(1).getType()) return null;
        try {
            Matcher m = KEY.matcher(String.valueOf(v));
            return m.find() ? m.group(1) : null;
        } catch (Throwable e) {
            return null;
        }
    }
}
