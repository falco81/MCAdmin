package mcadmin.inner;

import org.objectweb.asm.ClassReader;
import org.objectweb.asm.ClassVisitor;
import org.objectweb.asm.ClassWriter;
import org.objectweb.asm.MethodVisitor;
import org.objectweb.asm.Opcodes;
import org.objectweb.asm.Type;

/** Adds the two calls into the method that contains a text. */
public final class Patch {
    private static final int API = Opcodes.ASM9;

    private Patch() {}

    /** Returns the changed class, or nothing when there is no such method. */
    public static byte[] patch(byte[] b, final String text, final String begin, final String end) {
        byte[] in = b.clone();
        // The library knows classes only up to some version of Java. Newer ones have the same form.
        int version = (in[6] & 255) << 8 | in[7] & 255;
        if (version > 65) in[7] = 65;
        final ClassReader r = new ClassReader(in);
        final String[] found = {null, null};
        r.accept(new ClassVisitor(API) {
            @Override
            public MethodVisitor visitMethod(int access, final String name, final String desc, String signature, String[] exceptions) {
                if ((access & (Opcodes.ACC_STATIC | Opcodes.ACC_SYNTHETIC)) != 0 || !desc.endsWith(")V") || name.startsWith("<")) return null;
                Type[] args = Type.getArgumentTypes(desc);
                // A ticker has no argument, a creature is the only one.
                if (text.startsWith("Ticking") ? args.length != 0 : args.length != 1 || args[0].getSort() != Type.OBJECT) return null;
                return new MethodVisitor(API) {
                    @Override
                    public void visitLdcInsn(Object value) {
                        if (text.equals(value)) {
                            found[0] = name;
                            found[1] = desc;
                        }
                    }
                };
            }
        }, ClassReader.SKIP_DEBUG | ClassReader.SKIP_FRAMES);
        if (found[0] == null) return null;
        final int which = found[1].startsWith("()") ? 0 : 1;
        ClassWriter w = new ClassWriter(r, ClassWriter.COMPUTE_MAXS);
        r.accept(new ClassVisitor(API, w) {
            @Override
            public MethodVisitor visitMethod(int access, String name, String desc, String signature, String[] exceptions) {
                MethodVisitor m = super.visitMethod(access, name, desc, signature, exceptions);
                if (!name.equals(found[0]) || !desc.equals(found[1])) return m;
                return new MethodVisitor(API, m) {
                    @Override
                    public void visitCode() {
                        super.visitCode();
                        call(begin);
                    }

                    @Override
                    public void visitInsn(int op) {
                        if (op == Opcodes.RETURN) call(end);
                        super.visitInsn(op);
                    }

                    // Only classes of Java are used, every class of the game sees them.
                    private void call(String key) {
                        super.visitMethodInsn(Opcodes.INVOKESTATIC, "java/lang/System", "getProperties", "()Ljava/util/Properties;", false);
                        super.visitLdcInsn(key);
                        super.visitMethodInsn(Opcodes.INVOKEVIRTUAL, "java/util/Properties", "get", "(Ljava/lang/Object;)Ljava/lang/Object;", false);
                        super.visitTypeInsn(Opcodes.CHECKCAST, "java/util/function/Consumer");
                        super.visitVarInsn(Opcodes.ALOAD, which);
                        super.visitMethodInsn(Opcodes.INVOKEINTERFACE, "java/util/function/Consumer", "accept", "(Ljava/lang/Object;)V", true);
                    }
                };
            }
        }, 0);
        byte[] out = w.toByteArray();
        out[6] = (byte) (version >> 8);
        out[7] = (byte) version;
        return out;
    }
}
