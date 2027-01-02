//go:build android || nsgoandroidhost

package android

// networkChanged gives every surface's environment the network msgNetwork reports, on the reader goroutine. Views report it too, but only while they are attached.
func (s *surface) networkChanged(bits byte) {
	s.envMu.Lock()
	env := s.env
	env.Network = networkOf(bits)
	if !env.Equal(s.env) {
		s.env = env
		if s.engine != nil {
			s.engine.SetEnvironment(env)
		}
	}
	s.envMu.Unlock()
	s.omu.Lock()
	defer s.omu.Unlock()
	for _, o := range s.overlays {
		env := o.initEnv
		env.Network = networkOf(bits)
		if o.ended || env.Equal(o.initEnv) {
			continue
		}
		o.initEnv = env
		if o.engine != nil {
			o.engine.SetEnvironment(env)
		}
	}
}
