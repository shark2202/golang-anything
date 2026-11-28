package drivers

// RubyRecord 是 Ruby 的录制驱动。argv：源根目录、单元路径、输入用例、
// 输出用例、接收者（模块/类名；顶层方法为空）。它按调用方的方式
// require 文件，并用 send 调用方法。
const RubyRecord = `# 由 golang-anything 生成。为 record 运行原始文件。
require 'json'
require 'base64'

source_root, unit, cases_in, out, receiver = ARGV
$LOAD_PATH.unshift(source_root)
require File.expand_path(unit, source_root)

def dec(v)
  if v.is_a?(Array)
    v.map { |x| dec(x) }
  elsif v.is_a?(Hash)
    if v.size == 1 && v.key?('$num')
      case v['$num']
      when 'NaN' then Float::NAN
      when 'Infinity' then Float::INFINITY
      when '-Infinity' then -Float::INFINITY
      when '-0' then -0.0
      end
    elsif v.size == 1 && v.key?('$bytes')
      Base64.strict_decode64(v['$bytes'])
    else
      v.each_with_object({}) { |(k, x), o| o[k] = dec(x) }
    end
  else
    v
  end
end

def enc(v)
  case v
  when nil
    nil
  when Float
    if v.nan?
      {'$num' => 'NaN'}
    elsif v.infinite? == 1
      {'$num' => 'Infinity'}
    elsif v.infinite? == -1
      {'$num' => '-Infinity'}
    elsif v.zero? && (1.0 / v) < 0
      {'$num' => '-0'}
    else
      v
    end
  when String, Integer, TrueClass, FalseClass
    v
  when Array
    v.map { |x| enc(x) }
  when Hash
    if v.keys.all? { |k| k.is_a?(String) }
      v.each_with_object({}) { |(k, x), o| o[k] = enc(x) }
    else
      {'$repr' => v.inspect}
    end
  else
    {'$repr' => v.inspect}
  end
end

target = receiver.to_s.empty? ? Object : Object.const_get(receiver)
File.open(out, 'w') do |f|
  File.readlines(cases_in, chomp: true).each do |line|
    next if line.strip.empty?
    call = JSON.parse(line)
    case_obj = {'fn' => call['fn'], 'args' => call['args'] || []}
    begin
      result = target.send(call['fn'], *dec(call['args'] || []))
      case_obj['ok'] = enc(result)
    rescue Exception => e
      case_obj['err'] = e.class.name + ': ' + e.message.to_s
    end
    f.puts(JSON.generate(case_obj))
  end
end
`
