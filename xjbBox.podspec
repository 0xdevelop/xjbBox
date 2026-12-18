Pod::Spec.new do |spec|
  spec.name         = 'xjbBox'
  spec.version      = '1.0.0'
  spec.summary      = 'A short description of xjbBox.'
  spec.homepage     = 'https://github.com/0xdevelop/xjbBox'
  spec.license      = { :type => 'MIT', :file => 'LICENSE' }
  spec.author       = { '0xdevelop' => 'https://github.com/0xdevelop/xjbBox' }
  spec.source       = { :git => 'https://github.com/0xdevelop/xjbBox.git', :tag => '0.0.1' }
  spec.source_files = 'xjb_*/**/*.{h,m,swift}'
  spec.requires_arc = true
end
