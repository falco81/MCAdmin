package mcadmin.meter;

import java.io.InputStream;
import java.lang.reflect.Method;

/** Loads the part that changes classes together with its library apart from everything else, so that they never meet the ones of the game. */
final class Inner extends ClassLoader {
    private Inner() {
        super(null);
    }

    static Method load() throws Exception {
        return new Inner().loadClass("mcadmin.inner.Patch").getMethod("patch", byte[].class, String.class, String.class, String.class);
    }

    @Override
    protected Class<?> findClass(String name) throws ClassNotFoundException {
        try (InputStream in = Agent.class.getResourceAsStream("/inner/" + name.replace('.', '/') + ".bin")) {
            if (in == null) throw new ClassNotFoundException(name);
            byte[] b = Agent.all(in);
            return defineClass(name, b, 0, b.length);
        } catch (java.io.IOException e) {
            throw new ClassNotFoundException(name, e);
        }
    }
}
